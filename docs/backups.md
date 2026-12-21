# Pi Database Backup and Recovery

The Pi is the authoritative history and alert store. The existing development
server will fetch weekly consistent SQLite snapshots over private SSH and retain
the four most recent verified successful copies. Do not use a VPS database or
DigitalOcean backup add-on for the selected topology. Camera media is transient
and excluded; camera budget state and secrets need their own operational recovery.

## Export and verification

The axocare-pi -backup command uses SQLite's online backup API, including committed
WAL data. It refuses an existing destination and verifies integrity before success.
It does not simply copy the active main file. A schema-v1 store migrates additively;
keep the matching release/schema identity with snapshots.

Install deploy/axocare-backup-export as a fixed private SSH command, running as
axocare with access to the measurement DB. It stages a private consistent snapshot,
streams it to stdout, then removes temporary files. The development-server script
scripts/backup-pi.py locks the local destination, bounds SSH execution to thirty
minutes, verifies SQLite integrity, records schema/checksum/size, and publishes
both snapshot and metadata before rotating old successful copies.

```sh
python3 /opt/axocare/scripts/backup-pi.py axocare-backup /srv/backups/axocare
```

Configure the alias/key for the private LAN or existing Tailscale subnet-router
path. Prefer an authorized_keys entry with restrict and a forced fixed export
command; do not grant arbitrary remote command execution with that key. Do not
expose SSH, a backup endpoint or the SQLite file publicly.

Schedule Sunday 03:00 UTC on the development server. Use its
supported timezone-aware scheduler; do not assume every cron implements CRON_TZ.
Retry failed jobs twice within an hour. Failed copies, integrity failures,
overlapping jobs and an offline development server must not rotate valid copies.
Log exhausted retries and review overdue backups; the independent backup watchdog
remains deferred.

## Restore

1. Select a verified snapshot and matching metadata; verify its SHA-256 and SQLite
   integrity before touching the installation.
2. Stop the Pi monitoring service. Preserve its current DB/WAL/SHM together for
   diagnosis, then restore into a clean store path with correct private ownership.
3. Use the matching release or supported additive migrations. The previous binary
   rejects schema v2, so binary rollback also requires the corresponding backup.
4. Start with notification delivery suppressed and confirm fresh hardware/clock
   observations. Reconcile incident/outbox state before resuming delivery. A
   rolled-back provider result may be uncertain and a retry can duplicate.
5. Verify current/history queries and the local-only upload configuration. Restore
   Pushover/config secrets separately through their private provisioning process.

Test restoration on an isolated store before production acceptance and rehearse
quarterly. With weekly success, history recovery can lose approximately seven
days; missed jobs extend that interval. Local history is not an external backup
until the development server has verified and retained its snapshot.
