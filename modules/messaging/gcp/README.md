# messaging/gcp

Google Cloud Pub/Sub backend for [messaging](../README.md).

```go
bus := messaging.New(app, gcp.New(app))
```

```yaml
gcp_pubsub:
  project_id: my-project
```

## Zero-config behaviour

- Credentials come from Application Default Credentials: the workload identity on GKE or Cloud Run, or `GOOGLE_APPLICATION_CREDENTIALS` elsewhere.
- Topics are Pub/Sub topics. Each consumer group gets one subscription per topic, named `<group>_<topic>` (characters Pub/Sub doesn't allow become `_`). Every handler gets every message, and replicas share a subscription.
- Missing topics and subscriptions are created at start. Set `create_resources: false` when they're managed elsewhere (Terraform) and the service account may only publish and subscribe.
- A nack makes Pub/Sub redeliver the message, by default at once. Pub/Sub doesn't report delivery counts without a dead-letter policy, so messaging counts them in the process for `max_deliveries` (see [messaging](../README.md)). Configure a retry backoff on the subscription if redeliveries should wait.

## Configuration (`gcp_pubsub` section)

| Key | Default |
|---|---|
| `project_id` | required |
| `emulator_host` | | `host:port` of the Pub/Sub emulator; no credentials needed |
| `create_resources` | `true` |
| `connect_timeout` | `10s` |
| `publish_timeout` | `10s` |

## Testing

`containers.PubSub(t)` starts the emulator. Use a fresh `project_id` per test to keep tests apart.
