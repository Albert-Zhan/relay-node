package controller

import (
	"errors"
	"testing"

	"github.com/xtls/xray-core/features/inbound"
)

type pairTestHandler struct {
	inbound.Handler
	fail   bool
	closes int
}

func (h *pairTestHandler) Start() error {
	if h.fail {
		return errors.New("bind failed")
	}
	return nil
}

func (h *pairTestHandler) Close() error {
	h.closes++
	return nil
}

func TestPairedInboundRollback(t *testing.T) {
	for _, fail := range []int{0, 1, 2} {
		a, b := &pairTestHandler{fail: fail == 1}, &pairTestHandler{fail: fail == 2}
		p := &pairedInbound{Handler: a, second: b}
		if (p.Start() == nil) != (fail == 0) || fail != 0 && (a.closes != 1 || b.closes != 1) {
			t.Fatal("partial bind", fail)
		}
		if p.Close() != nil || a.closes != 1 || b.closes != 1 {
			t.Fatal("incorrect cleanup", fail)
		}
	}
}
