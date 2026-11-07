package controller

import (
	"context"
	"errors"
	"fmt"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/proxy"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/common/limiter"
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
	if handler != nil {
		return handler.Close()
	}
	return err
}

func (c *Controller) addInbound(config *core.InboundHandlerConfig) error {
	rawHandler, err := core.CreateObject(c.server, config)
	if err != nil {
		return err
	}
	handler, ok := rawHandler.(inbound.Handler)
	if !ok {
		return fmt.Errorf("not an InboundHandler: %s", err)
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
		return fmt.Errorf("not an InboundHandler: %s", err)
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

func (c *Controller) addUsers(users []*protocol.User, tag string) error {
	handler, err := c.ibm.GetHandler(context.Background(), tag)
	if err != nil {
		return fmt.Errorf("no such inbound tag: %s", err)
	}
	inboundInstance, ok := handler.(proxy.GetInbound)
	if !ok {
		return fmt.Errorf("handler %s has not implemented proxy.GetInbound", tag)
	}

	userManager, ok := inboundInstance.GetInbound().(proxy.UserManager)
	if !ok {
		return fmt.Errorf("handler %s has not implemented proxy.UserManager", tag)
	}
	var added []string
	rollback := func(cause error) error {
		var errs []error
		for _, email := range added {
			errs = append(errs, accountError(accountUID(email), "rollback_add", userManager.RemoveUser(context.Background(), email)))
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
		mUser, err := item.ToMemoryUser()
		if err != nil {
			return rollback(accountError(accountUID(item.Email), "decode", err))
		}
		err = userManager.AddUser(context.Background(), mUser)
		if err != nil {
			return rollback(accountError(accountUID(mUser.Email), "add", err))
		}
		added = append(added, mUser.Email)
	}
	return nil
}

func (c *Controller) removeUsers(users []string, tag string) error {
	handler, err := c.ibm.GetHandler(context.Background(), tag)
	if err != nil {
		return fmt.Errorf("no such inbound tag: %s", err)
	}
	inboundInstance, ok := handler.(proxy.GetInbound)
	if !ok {
		return fmt.Errorf("handler %s is not implement proxy.GetInbound", tag)
	}

	userManager, ok := inboundInstance.GetInbound().(proxy.UserManager)
	if !ok {
		return fmt.Errorf("handler %s does not implement proxy.UserManager", tag)
	}
	for _, email := range users {
		err = userManager.RemoveUser(context.Background(), email)
		if err != nil {
			return accountError(accountUID(email), "remove", err)
		}
	}
	return nil
}

func (c *Controller) AddInboundLimiter(tag string, nodeSpeedLimit uint64, userList *[]api.UserInfo, globalDeviceLimitConfig *limiter.GlobalDeviceLimitConfig) error {
	err := c.dispatcher.Limiter.AddInboundLimiter(tag, nodeSpeedLimit, userList, globalDeviceLimitConfig)
	return err
}

func (c *Controller) UpdateInboundLimiter(tag string, updatedUserList *[]api.UserInfo) error {
	err := c.dispatcher.Limiter.UpdateInboundLimiter(tag, updatedUserList)
	return err
}

func (c *Controller) DeleteInboundLimiter(tag string) error {
	err := c.dispatcher.Limiter.DeleteInboundLimiter(tag)
	return err
}

func (c *Controller) GetOnlineDevice(tag string) (*[]api.OnlineUser, error) {
	return c.dispatcher.Limiter.GetOnlineDevice(tag)
}

func (c *Controller) UpdateRule(tag string, newRuleList []api.DetectRule) error {
	err := c.dispatcher.RuleManager.UpdateRule(tag, newRuleList)
	return err
}

func (c *Controller) GetDetectResult(tag string) (*[]api.DetectResult, error) {
	return c.dispatcher.RuleManager.GetDetectResult(tag)
}
