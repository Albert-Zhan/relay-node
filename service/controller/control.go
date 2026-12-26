package controller

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/proxy"
)

func (c *Controller) removeInbound(tag string) error {
	err := c.ibm.RemoveHandler(context.Background(), tag)
	if errors.Is(err, common.ErrNoClue) && tag != "" {
		return nil // Repeating a partially completed teardown is safe.
	}
	return err
}

func (c *Controller) removeOutbound(tag string) error {
	handler := c.obm.GetHandler(tag)
	if handler == nil {
		return nil
	}
	err := c.obm.RemoveHandler(context.Background(), tag)
	if err != nil {
		return err // Keep a registered outbound usable until removal succeeds.
	}
	return handler.Close()
}

func (c *Controller) addInbound(config *core.InboundHandlerConfig) error {
	return c.addInboundSet(config, nil)
}

// Both Xray receivers use the original tag: routing, accounting, access
// control and connection budgets continue to see one logical inbound.
type pairedInbound struct {
	inbound.Handler
	second inbound.Handler
	once   sync.Once
	closed error
}

func (p *pairedInbound) Start() error {
	if err := p.Handler.Start(); err != nil {
		return errors.Join(err, p.Close())
	}
	if err := p.second.Start(); err != nil {
		return errors.Join(err, p.Close())
	}
	return nil
}

func (p *pairedInbound) Close() error {
	p.once.Do(func() { p.closed = errors.Join(p.second.Close(), p.Handler.Close()) })
	return p.closed
}

func (c *Controller) addInboundSet(config, secondary *core.InboundHandlerConfig) error {
	rawHandler, err := core.CreateObject(c.server, config)
	if err != nil {
		return err
	}
	handler, ok := rawHandler.(inbound.Handler)
	if !ok {
		return fmt.Errorf("expected inbound handler, got %T", rawHandler)
	}
	if secondary != nil {
		raw, err := core.CreateObject(c.server, secondary)
		if err != nil {
			return errors.Join(err, handler.Close())
		}
		second, ok := raw.(inbound.Handler)
		if !ok {
			return errors.Join(fmt.Errorf("expected secondary inbound handler, got %T", raw), handler.Close())
		}
		handler = &pairedInbound{Handler: handler, second: second}
	}
	if err := c.ibm.AddHandler(context.Background(), handler); err != nil {
		var cleanupErr error
		if actual, _ := c.ibm.GetHandler(context.Background(), config.Tag); actual == handler {
			cleanupErr = c.removeInbound(config.Tag)
			if cleanupErr != nil {
				c.cleanupPlans = append(c.cleanupPlans, handlerPlan{in: config})
			}
		}
		return errors.Join(err, cleanupErr, handler.Close())
	}
	return nil
}

func (c *Controller) addOutbound(config *core.OutboundHandlerConfig) error {
	rawHandler, err := core.CreateObject(c.server, config)
	if err != nil {
		return err
	}
	handler, ok := rawHandler.(outbound.Handler)
	if !ok {
		return fmt.Errorf("expected outbound handler, got %T", rawHandler)
	}

	if err := c.obm.AddHandler(context.Background(), handler); err != nil {
		var cleanupErr error
		if actual := c.dispatcher.Manager.GetHandler(config.Tag); actual == handler {
			cleanupErr = c.obm.RemoveHandler(context.Background(), config.Tag)
			if cleanupErr != nil {
				c.cleanupPlans = append(c.cleanupPlans, handlerPlan{out: config})
			}
		}
		return errors.Join(err, cleanupErr, handler.Close())
	}
	return nil
}

func (c *Controller) userManagers(tag string) ([]proxy.UserManager, error) {
	handler, err := c.ibm.GetHandler(context.Background(), tag)
	if err != nil {
		return nil, fmt.Errorf("no such inbound tag: %s", err)
	}
	handlers := []inbound.Handler{handler}
	if pair, ok := handler.(*pairedInbound); ok {
		handlers = []inbound.Handler{pair.Handler, pair.second}
	}
	managers := make([]proxy.UserManager, 0, len(handlers))
	for _, h := range handlers {
		instance, ok := h.(proxy.GetInbound)
		if !ok {
			return nil, fmt.Errorf("handler %s has not implemented proxy.GetInbound", tag)
		}
		manager, ok := instance.GetInbound().(proxy.UserManager)
		if !ok {
			return nil, fmt.Errorf("handler %s has not implemented proxy.UserManager", tag)
		}
		managers = append(managers, manager)
	}
	return managers, nil
}

func (c *Controller) addUsers(users []*protocol.User, tag string) error {
	managers, err := c.userManagers(tag)
	if err != nil {
		return err
	}
	type addition struct {
		manager proxy.UserManager
		email   string
	}
	var added []addition
	rollback := func(cause error) error {
		var errs []error
		for _, a := range added {
			errs = append(errs, accountError(accountUID(a.email), "rollback_add", a.manager.RemoveUser(context.Background(), a.email)))
		}
		cleanupErr := errors.Join(errs...)
		if cleanupErr != nil {
			c.nodeDirty = true
		}
		return errors.Join(cause, cleanupErr)
	}
	for _, item := range users {
		if item == nil {
			return rollback(fmt.Errorf("invalid user account"))
		}
		for _, manager := range managers {
			u, err := item.ToMemoryUser()
			if err != nil {
				return rollback(accountError(accountUID(item.Email), "decode", err))
			}
			if err := manager.AddUser(context.Background(), u); err != nil {
				return rollback(accountError(accountUID(u.Email), "add", err))
			}
			added = append(added, addition{manager, u.Email})
		}
	}
	return nil
}

func (c *Controller) removeUsers(users []string, tag string) error {
	managers, err := c.userManagers(tag)
	if err != nil {
		return err
	}
	for _, email := range users {
		for _, manager := range managers {
			if err := manager.RemoveUser(context.Background(), email); err != nil {
				// A partial revocation must suspend both sockets before retry.
				if len(managers) > 1 {
					c.nodeDirty = true
				}
				return accountError(accountUID(email), "remove", err)
			}
		}
	}
	return nil
}
