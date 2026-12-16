The application is now named **Oss Uploader**. Bucket and directory prefix are configurable in account settings. Existing accounts default to their original destination, and historical tasks retain their own paths.

Existing versions 1.2.0 and 1.3.0 can update using the unchanged signed update directory:

https://shuaibingren.github.io/oss-uploader/updates/

Pause transfers, check for updates, exit, then reopen the original launcher. Credentials, upload tasks and checkpoints stay in the existing local Windows user directory.

The complete Windows package includes OssUploader.exe, a compatible HuabioUploader.exe launcher, and official ossutil 1.7.19 and 2.4.1 binaries.

Source changes on main trigger Linux and native Windows tests, version selection, signed builds, GitHub Releases and Pages deployment. The signing seed is provided through a repository Actions secret and is never committed or bundled.
