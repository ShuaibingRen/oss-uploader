Upload tasks now enable native ossutil info logging by default for both bundled engines. The account dialog adds an info/debug selector, effective when starting or resuming the next operation. Existing accounts default to info. Task storage and multipart checkpoints retain their existing locations.

Upload logs now creates a diagnostic ZIP containing the selected task's GUI events, native ossutil logs, stdout/stderr, command results and error reports. It uploads within the existing authorized prefix at log/<task-id>/<timestamp>.zip, using the current upload permission. Credentials, tokens, authorization headers and signatures are redacted before upload. File names, paths, error codes and RequestId are retained for troubleshooting. Source data, configuration files and checkpoints are excluded.

Use the Local logs button to open the log directory. Native debug logs can contain authentication information, so use Upload logs to share the redacted bundle. Logs from before this update cannot be recreated. Reproduce the failure after enabling debug to capture detailed information.

Validated with both official ossutil engines at info/debug levels, checkpoint resume with native logging, and a simulated AccessDenied upload followed by diagnostic ZIP upload. The built-in update address continues to work without manual configuration.
