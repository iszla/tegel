package messaging

import (
	"github.com/ThreeDotsLabs/watermill/message"
	"github.com/ThreeDotsLabs/watermill/pubsub/gochannel"
)

// InMemory is a broker inside the process. Messages are lost on restart and
// aren't shared between replicas: use it for tests, and for single-instance
// apps that can afford to lose in-flight messages.
type InMemory struct {
	ch *gochannel.GoChannel
}

// NewInMemory returns an in-process broker.
func NewInMemory() *InMemory {
	return &InMemory{ch: gochannel.NewGoChannel(gochannel.Config{OutputChannelBuffer: 64}, nil)}
}

// Publisher implements Broker.
func (b *InMemory) Publisher() (message.Publisher, error) { return b.ch, nil }

// Subscriber implements Broker. Every subscriber gets every message.
func (b *InMemory) Subscriber(string) (message.Subscriber, error) { return b.ch, nil }
