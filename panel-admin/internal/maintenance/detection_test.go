package maintenance

import (
	"context"
	"testing"
)

func TestCanceledWorkerDoesNotTouchStorage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	(&Detection{}).Run(ctx)
}
