Local diagnostics now rotate automatically. Each GUI/native/stdout/stderr log retains an 8 MiB current file plus two backups. Native files are checked every five seconds and after each command. Rotation copies the recent tail and truncates the append file without restarting ossutil; a few concurrent log lines may be lost, so these logs are diagnostic rather than audit records.

At startup and every minute, local logs and task error reports older than 14 days are removed. If their total size exceeds 512 MiB, the oldest files are removed first. Active logs, diagnostic snapshots and files modified in the last two minutes are protected; the total may temporarily exceed this cleanup target. Empty log directories are removed. Credentials, tasks, checkpoints, datasets and OSS objects are outside the cleanup scope.

Fix ossutil 1.7.19 native logs being written beside the executable rather than inside the task directory. Existing shared logs are migrated into logs/legacy/ with only the latest 8 MiB retained. New per-task native logs and rotated backups are included in redacted diagnostic ZIPs.

Validated with both official ossutil engines, including native file rotation during multipart upload, continued log writes, checkpoint resume, retention scope, age/quota cleanup and legacy log migration. Info remains the default; debug is available for troubleshooting.
