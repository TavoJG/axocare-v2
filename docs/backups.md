# Database Backup and Recovery Design

Status: Weekly external database backup and retention of four successful copies
approved; engineering defaults are specified in the operations runbook. No cron job or
infrastructure changes have been made.

## Selected responsibility

The owner's existing development server will run a weekly cron job to back up the VPS
SQLite database. Do not enable DigitalOcean automatic backups or include their
add-on cost. This is a database backup, not a complete VPS image or camera archive.

Keep the four most recent successful weekly snapshots. Rotate older copies only
after a new snapshot has been transferred and verified successfully. Failed or
missed jobs must not delete retained valid copies merely because they are older
than four calendar weeks.

The VPS database contains remote history, summaries, health and incident state,
and pending notifications. Keep its schema version with the backup metadata.
The Pi's local database and outbound queue are separate stores; replay from the
Pi may recover some gaps but must not be treated as a substitute for backups.

## Proposed transfer process

The development server initiates a private authenticated connection over Tailscale
to the VPS. Use restricted backup access rather than a public backup endpoint.
Exact SSH access and command permissions belong in the deployment runbook.

Create a consistent snapshot using SQLite's online backup facility, such as the
SQLite shell backup command, and then transfer the completed snapshot. Do not
simply copy the live main database file while writes are active; WAL state and
concurrent writes can make that copy incomplete or inconsistent.

Allow at most one backup job at a time. Bound snapshot time, retry count, staging
space, and transfer duration. Verify the received snapshot with a checksum and a
SQLite integrity check before atomically marking it successful. Clean up bounded
temporary VPS files after transfer; a staging copy on the VPS is not the external
backup. Preserve the last known good external backup on failure.

Record backup completion time, snapshot time, schema version, size, and checksum.
Make failures and overdue backups visible. A powered-off development server or
lost Tailscale access means cron cannot complete its job; define retry and
overdue-notification behavior rather than assuming the schedule proves success.

## Restore scope

Restore into a clean VPS deployment using the matching application/migration
version and a verified database snapshot. Application code and deployment
documentation come from the project; secrets and certificate provisioning need
their own recovery procedure. Database copies do not restore the entire server.

Before resuming notification delivery, reconcile restored incident and delivery
state against fresh Pi reports. Old queued notifications must not create stale
alerts, and previously delivered notifications may have uncertain state after
rollback. Reset temperature continuity when a data gap prevents proving it.

Test restoration on an isolated instance before accepting the backup procedure.
With successful weekly backups, a VPS loss can require restoring a snapshot up
to approximately seven days old; missed jobs can extend that window. Pi replay
may recover some newer measurements but is not guaranteed to recover all remote
state. Define the restore-time objective and overdue-backup response separately.

## Deployment defaults and verification

- Default Sunday 03:00 America/Mexico_City, two retries within one hour and thirty
  minutes per attempt. Log a failure if these are exhausted; no external backup
  watchdog is configured in V1. Operator review is required for overdue backups.
- Development-server destination, capacity, and access. Retention is fixed at
  four successful weekly copies; implementation must follow the rotation rule above.
- Maximum snapshot size/time, temporary disk reserve, and integrity-check timeout.
- No independent backup/VPS watchdog in V1; log failed jobs locally and require
  operator inspection, consistent with the deferred monitoring decision.
- Restore objectives and periodic restore-test schedule.
- Any additional backup scope for the Pi's local database or secret material.

Use the [operations runbook](operations.md) for staging reserves, isolated restore,
four-hour operator-started recovery objective, and quarterly restore rehearsal.
No complete VPS image backup or Pi database backup is included in V1.

## Source

- [SQLite online backup and live database copy options](https://sqlite.org/backup.html).
