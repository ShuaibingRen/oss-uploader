Oss Uploader 1.5.0 introduces a guided Windows workflow for upload, verification, and handoff. The destination shows a fixed OSS prefix beside an editable suffix for new tasks. Account configuration and the update download page are available from the menu.

New batches automatically fill missing files and retry size anomalies when the destination object can be attributed to the current batch. Historical tasks and previously populated destinations start with read-only verification. If repair is needed, review paths and byte counts and confirm the batch once. The application rechecks approved objects before writing and verifies the entire batch afterward.

Once verification passes, generate and copy a handoff summary with the OSS path, task ID, file count, and verification time. It can be sent to the reviewer using the usual communication channel.

The package continues to use ossutil 2.4.1 and the existing Windows account, task, checkpoint, and log directories.
