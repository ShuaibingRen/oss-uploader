Oss Uploader now ships and uses only ossutil 2.4.1. Data uploads, missing-file repairs and selected replacements use its default streaming CRC64 checks. A reported CRC64 mismatch fails the transfer. Read-only rechecks still compare file paths and byte counts.

Existing tasks first reconcile completed OSS objects and skip matching files. Files interrupted under ossutil 1.7.19 restart under 2.4.1. Resuming a 2.4.1 multipart upload requires ListParts permission to reuse uploaded parts. With upload and object-list permissions alone, the unfinished file can restart and the rest of the batch continues normally.

Validation covers CRC failures in single-request and multipart uploads, restricted-permission resume, the existing 2.4.1 checkpoint path, legacy task records and the single-binary installation package.
