The local user data directory is now %LOCALAPPDATA%\OssUploader\, matching the Oss Uploader product name. Task directory and Local logs open its tasks and logs subdirectories.

On first launch, the app automatically migrates the previous HuabioUploader directory while preserving encrypted account credentials, upload task history, multipart checkpoints, reports and logs. Source datasets and OSS destinations remain unchanged. If both directories exist, the app preflights conflicts and merges non-conflicting files without overwriting data. A failed partial merge can resume on the next launch.

Verified multipart checkpoint reuse after migration with both official ossutil engines. Native Windows tests also verify that the migrated DPAPI account remains decryptable and its encrypted bytes are unchanged.

Legacy executable aliases and update signature identifiers are retained so existing clients can upgrade using Check for updates. Restart instructions now refer to the original launcher without the old product name.
