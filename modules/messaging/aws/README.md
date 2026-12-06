# messaging/aws

AWS backend for [messaging](../README.md): topics are SNS topics, and each consumer group reads from its own SQS queue subscribed to the topic (the SNS fan-out pattern).

```go
bus := messaging.New(app, aws.New(app))
```

```yaml
aws_messaging:
  region: eu-north-1
  account_id: "123456789012"
```

## Zero-config behaviour

- Credentials come from the default AWS chain: environment, shared config, or an ECS task / EC2 instance role.
- SNS topic names are the topic with characters SNS doesn't allow replaced by `_` (`orders.created` → `orders_created`).
- Queue names are `<group>_<topic>`, shortened with a hash suffix when longer than SQS's 80-character limit.
- Topics, queues, subscriptions and the queue access policy are created at start. Set `create_resources: false` when Terraform owns them.
- A nacked message becomes visible again after `visibility_timeout`, and SQS redelivers it then. SQS's receive count (`ApproximateReceiveCount`) is what messaging compares with `max_deliveries`, so the limit holds across replicas and restarts. A redrive policy (DLQ) on the queues isn't needed; if you add one, give it a higher `maxReceiveCount` than `max_deliveries`, or SQS moves the message before the poison topic gets it.

## Configuration (`aws_messaging` section)

| Key | Default |
|---|---|
| `region` | required |
| `account_id` | required (used to build topic ARNs) |
| `endpoint` | | LocalStack, e.g. `http://localhost:4566`; static test credentials are used |
| `create_resources` | `true` |
| `visibility_timeout` | `3m` |
| `workers` | `1` (concurrent receivers per handler) |

## Testing

`containers.AWS(t)` starts LocalStack with SNS and SQS.
