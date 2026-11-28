package cli

import (
	"context"
	"testing"
	"time"
)

func TestEmbeddedCLIsMatchLock(t *testing.T) {
	runner, err := Materialize(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Cleanup)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := runner.CheckVersions(ctx); err != nil {
		t.Fatal(err)
	}
}
