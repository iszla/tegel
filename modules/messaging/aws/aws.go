// Package aws is the AWS backend for modules/messaging: topics are SNS
// topics, and each consumer group reads from its own SQS queue subscribed
// to them.
package aws

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ThreeDotsLabs/watermill"
	"github.com/ThreeDotsLabs/watermill-aws/sns"
	"github.com/ThreeDotsLabs/watermill-aws/sqs"
	"github.com/ThreeDotsLabs/watermill/message"
	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	amazonsns "github.com/aws/aws-sdk-go-v2/service/sns"
	amazonsqs "github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/modules/messaging"
)

// Config is the aws_messaging config section.
type Config struct {
	Region    string `config:"region"`
	AccountID string `config:"account_id"`
	// Endpoint overrides the AWS endpoints, e.g. LocalStack's
	// http://localhost:4566. Static test credentials are used with it.
	Endpoint          string        `config:"endpoint"`
	CreateResources   bool          `config:"create_resources"`
	VisibilityTimeout time.Duration `config:"visibility_timeout"`
	Workers           int           `config:"workers"`
}

// DefaultConfig returns the defaults.
func DefaultConfig() Config {
	return Config{CreateResources: true, VisibilityTimeout: 3 * time.Minute, Workers: 1}
}

// Validate checks the config.
func (c Config) Validate() error {
	var errs []error
	if c.Region == "" {
		errs = append(errs, errors.New("region is required"))
	}
	if len(c.AccountID) != 12 {
		errs = append(errs, errors.New("account_id must be the 12-digit AWS account ID"))
	}
	if c.VisibilityTimeout < time.Second || c.Workers < 1 {
		errs = append(errs, errors.New("visibility_timeout must be at least 1s and workers at least 1"))
	}
	return errors.Join(errs...)
}

// Broker connects to SNS and SQS.
type Broker struct {
	cfg  Config
	wlog watermill.LoggerAdapter

	mu     sync.Mutex
	aws    *awssdk.Config
	pub    *sns.Publisher
	subs   []*sns.Subscriber
	topics sns.TopicResolver
}

// New configures the broker. Credentials come from the default AWS chain
// (environment, shared config, instance or task role). Pass it to
// messaging.New.
func New(app *core.App) *Broker {
	b := &Broker{cfg: DefaultConfig(), wlog: watermill.NewSlogLogger(app.Logger("messaging.aws"))}
	if err := app.Bind("aws_messaging", &b.cfg); err != nil {
		return b
	}
	app.Hook(core.Hook{Name: "aws_messaging", Start: b.start, Stop: b.stop})
	return b
}

// TopicName is the SNS topic name used for topic: SNS allows only letters,
// digits, - and _.
func TopicName(topic string) string { return sanitize(topic, 256) }

// QueueName is the SQS queue used by group for topic.
func QueueName(group, topic string) string { return sanitize(group+"_"+topic, 80) }

func sanitize(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
	if len(s) > limit {
		sum := sha256.Sum256([]byte(s))
		s = s[:limit-9] + "_" + hex.EncodeToString(sum[:4])
	}
	return s
}

type topicResolver struct{ region, account string }

func (r topicResolver) ResolveTopic(_ context.Context, topic string) (sns.TopicArn, error) {
	return sns.GenerateTopicArn(r.region, r.account, TopicName(topic))
}

func (b *Broker) snsOpts() []func(*amazonsns.Options) {
	if b.cfg.Endpoint == "" {
		return nil
	}
	return []func(*amazonsns.Options){func(o *amazonsns.Options) { o.BaseEndpoint = awssdk.String(b.cfg.Endpoint) }}
}

func (b *Broker) sqsOpts() []func(*amazonsqs.Options) {
	if b.cfg.Endpoint == "" {
		return nil
	}
	return []func(*amazonsqs.Options){func(o *amazonsqs.Options) { o.BaseEndpoint = awssdk.String(b.cfg.Endpoint) }}
}

func (b *Broker) start(ctx context.Context) error {
	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(b.cfg.Region)}
	if b.cfg.Endpoint != "" {
		opts = append(opts, awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider("test", "test", "")))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return fmt.Errorf("aws messaging: loading AWS config: %w", err)
	}
	resolver := topicResolver{region: b.cfg.Region, account: b.cfg.AccountID}
	pub, err := sns.NewPublisher(sns.PublisherConfig{
		AWSConfig: cfg, OptFns: b.snsOpts(), TopicResolver: resolver,
		DoNotCreateTopicIfNotExists: !b.cfg.CreateResources,
		Marshaler:                   sns.DefaultMarshalerUnmarshaler{},
	}, b.wlog)
	if err != nil {
		return fmt.Errorf("aws messaging: publisher: %w", err)
	}
	b.mu.Lock()
	b.aws, b.pub, b.topics = &cfg, pub, resolver
	b.mu.Unlock()
	return nil
}

func (b *Broker) stop(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	var errs []error
	for _, s := range b.subs {
		errs = append(errs, s.Close())
	}
	b.subs, b.pub = nil, nil
	return errors.Join(errs...)
}

// Publisher implements messaging.Broker.
func (b *Broker) Publisher() (message.Publisher, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pub == nil {
		return nil, errors.New("aws messaging: not started")
	}
	return b.pub, nil
}

// Subscriber implements messaging.Broker: group gets one SQS queue per
// topic, subscribed to the topic's SNS topic.
func (b *Broker) Subscriber(group string) (message.Subscriber, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.aws == nil {
		return nil, errors.New("aws messaging: not started")
	}
	sub, err := sns.NewSubscriber(sns.SubscriberConfig{
		AWSConfig: *b.aws, OptFns: b.snsOpts(), TopicResolver: b.topics,
		GenerateSqsQueueName: func(_ context.Context, arn sns.TopicArn) (string, error) {
			name, err := sns.ExtractTopicNameFromTopicArn(arn)
			return QueueName(group, string(name)), err
		},
		DoNotCreateSqsSubscription: !b.cfg.CreateResources,
	}, sqs.SubscriberConfig{
		AWSConfig: *b.aws, OptFns: b.sqsOpts(),
		DoNotCreateQueueIfNotExists: !b.cfg.CreateResources,
		QueueConfigAttributes:       sqs.QueueConfigAttributes{VisibilityTimeout: strconv.Itoa(int(b.cfg.VisibilityTimeout.Seconds()))},
		ConsumeWorkers:              b.cfg.Workers,
		GenerateReceiveMessageInput: receiveWithCount,
		Unmarshaler:                 countingUnmarshaler{},
	}, b.wlog)
	if err != nil {
		return nil, fmt.Errorf("aws messaging: subscriber: %w", err)
	}
	b.subs = append(b.subs, sub)
	return &subscriber{Subscriber: sub, b: b}, nil
}

// subscriber creates the SNS topic before subscribing, so consumers can
// start before anything was published.
type subscriber struct {
	*sns.Subscriber
	b *Broker
}

func (s *subscriber) Subscribe(ctx context.Context, topic string) (<-chan *message.Message, error) {
	if s.b.cfg.CreateResources {
		client := amazonsns.NewFromConfig(*s.b.aws, s.b.snsOpts()...)
		if _, err := client.CreateTopic(ctx, &amazonsns.CreateTopicInput{Name: awssdk.String(TopicName(topic))}); err != nil {
			return nil, fmt.Errorf("aws messaging: creating topic %s: %w", topic, err)
		}
	}
	return s.Subscriber.Subscribe(ctx, topic)
}

// receiveWithCount asks SQS for each message's receive count.
func receiveWithCount(ctx context.Context, queue sqs.QueueURL) (*amazonsqs.ReceiveMessageInput, error) {
	in, err := sqs.GenerateReceiveMessageInputDefault(ctx, queue)
	if err != nil {
		return nil, err
	}
	in.MessageSystemAttributeNames = append(in.MessageSystemAttributeNames, sqstypes.MessageSystemAttributeNameApproximateReceiveCount)
	return in, nil
}

// countingUnmarshaler passes SQS's receive count on to the bus
// (messaging.DeliveriesKey), so max_deliveries holds across replicas and
// restarts.
type countingUnmarshaler struct {
	sqs.DefaultMarshalerUnmarshaler
}

func (u countingUnmarshaler) Unmarshal(m *sqstypes.Message) (*message.Message, error) {
	msg, err := u.DefaultMarshalerUnmarshaler.Unmarshal(m)
	if err != nil {
		return nil, err
	}
	if n := m.Attributes[string(sqstypes.MessageSystemAttributeNameApproximateReceiveCount)]; n != "" {
		msg.Metadata.Set(messaging.DeliveriesKey, n)
	}
	return msg, nil
}

// RedeliverAfter implements messaging.Redeliverer: an unacknowledged
// message goes to another consumer after this long.
func (b *Broker) RedeliverAfter() time.Duration { return b.cfg.VisibilityTimeout }
