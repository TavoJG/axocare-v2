# Independent Monitor Watchdog

Current adaptation: AWS external monitoring is on standby and no Axocare VPS is
required. The Pi sends local Pushover notifications; a Pi or internet failure has
no independent notification. The previous VPS watchdog discussion below is
reference only. See the [current external-monitoring TODO](external-monitoring.md#todo-resume-aws-external-monitoring).

Status: Deferred by the owner. Do not deploy an independent VPS watchdog in V1.

The design accepts that a failed VPS/evaluator cannot reliably notify about its
own failure. VPS-based detection of missing Pi reports remains enabled. The
proposal below is retained only for future consideration, not as required work.

## Purpose

The VPS detects missing home reports. A separate hosted service must detect when
the VPS evaluator itself stops working, since a failed monitor cannot reliably
notify about its own failure.

## Proposed service and checks

Use hosted Healthchecks.io with its Pushover integration. Its Hobbyist plan is
currently USD 0/month for up to twenty checks. Two checks would cover this design:

1. VPS evaluation completion: send a private success ping after each minute-based
   evaluation completes and its required state/delivery work has been persisted.
   Proposed check period is one minute with a two-minute grace period.
2. Weekly backup completion: the development server reports success only after
   transfer and verification. Match the check to the eventual cron day/time and
   timezone; choose a grace period based on maximum expected backup runtime.

Do not implement the evaluator ping as a separate always-successful cron command.
It must represent progress in the real evaluation cycle. A home outage should
still permit successful VPS evaluation: persist the installation incident and
continue monitoring, rather than requiring fresh aquarium data to ping success.

Use bounded outbound timeouts. Watchdog unavailability must not block acquisition,
the remote evaluator, or local incident persistence. Keep ping URLs private;
never expose them through public status responses or frontend assets. No account,
check, subscription, or scheduled task has been created in this design session.

## Limits

The watchdog detects missing evaluation progress, not the physical cause of an
outage. The application can also be logically wrong while still pinging; meaningful
unit/contract and acceptance tests remain necessary. Pushover is shared delivery
infrastructure, so an outage of Pushover remains a blind spot unless an additional
channel is chosen. Checking public HTTPS availability is a separate optional
probe, not equivalent to evaluation completion.

## Sources

- [Healthchecks.io pricing](https://healthchecks.io/pricing/).
- [Period and grace configuration](https://healthchecks.io/docs/configuring_checks/).
- [Pushover integration](https://healthchecks.io/integrations/add_pushover/).
