package aws_test

import (
	"context"
	"strings"
	"testing"

	"github.com/iszla/tegel/modules/messaging/aws"
	"github.com/iszla/tegel/tegeltest"
)

func TestRegionAndAccountAreRequired(t *testing.T) {
	app := tegeltest.New(t)
	aws.New(app)
	err := app.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "region") || !strings.Contains(err.Error(), "account_id") {
		t.Fatalf("err %v", err)
	}
}

func TestNames(t *testing.T) {
	if got := aws.TopicName("orders.created"); got != "orders_created" {
		t.Errorf("topic %s", got)
	}
	long := aws.QueueName(strings.Repeat("g", 70), "orders.created")
	if len(long) != 80 || !strings.HasPrefix(long, "ggg") {
		t.Errorf("queue %s (%d)", long, len(long))
	}
	if aws.QueueName(strings.Repeat("g", 70), "a") == aws.QueueName(strings.Repeat("g", 70), "b") {
		t.Error("truncated names must stay unique")
	}
}
