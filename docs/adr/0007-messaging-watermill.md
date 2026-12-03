# 0007 — Messaging through Watermill

**Status:** accepted · 2026-12-02

`modules/messaging` integrates Watermill (lifecycle, logging, health, router). Each backend is its own module: `nats` (self-hosted default, fast in testcontainers), `sql` (with a transactional outbox for atomic save-and-publish), `gcp` (Pub/Sub) and `aws` (SNS/SQS). Kafka and RabbitMQ come in wave 2. `jobs` builds on messaging plus gocron, with leader election through a DB lock, so it works on any database.
