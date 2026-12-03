package gcp_test

import (
	"context"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/messaging/gcp"
	"github.com/iszla/tegel/tegeltest"
)

func TestProjectIsRequired(t *testing.T) {
	app := tegeltest.New(t)
	gcp.New(app)
	if err := app.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "project_id") {
		t.Fatalf("err %v", err)
	}
}

func TestSubscriptionNames(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"shop_receipts", "orders.created"}: "shop_receipts_orders.created",
		{"9lives", "a b"}:                   "s9lives_a_b",
	} {
		if got := gcp.SubscriptionName(in[0], in[1]); got != want {
			t.Errorf("%v: %s", in, got)
		}
	}
}
