Huabio Uploader 1.3.0 supports continuing an existing manually uploaded OSS directory. Files are compared by exact relative path and byte size. Matching files are skipped, missing or differently sized files are uploaded, and remote-only files are retained.

Download the complete Windows x64 ZIP for first installation. It includes official ossutil 1.7.19 and 2.4.1. Account credentials are configured locally through the GUI.

For application version 1.2.0 or later, use this HTTPS update directory in account settings:

https://shuaibingren.github.io/oss-uploader/updates/

Pause uploads before updating, then exit and reopen the original HuabioUploader.exe. Version 1.1.0 and earlier require a one-time manual upgrade with the complete ZIP.

Updates verify an Ed25519 signature and SHA-256. Application configuration, tasks and checkpoints stay in the local Windows user directory. Same-size content corruption is outside the file-size verification scope.

The executable was cross-compiled for Windows x64. Transfer and update logic passed automated tests on Linux. The Windows desktop interaction and restart step require real-machine verification.
