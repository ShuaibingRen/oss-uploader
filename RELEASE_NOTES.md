Software updates now use the built-in default HTTPS directory:

https://shuaibingren.github.io/oss-uploader/updates/

New installations and existing accounts with an empty update address can click Check for updates without manually entering a URL. The account dialog displays the default address. Saved custom HTTPS update directories keep priority, and clearing the field restores the default.

Checking for software updates also works before configuring an OSS account. Signature and SHA-256 verification remain enabled. Account credentials, upload tasks and checkpoints keep their existing locations.

Clients older than this release that have never configured any update URL need a one-time installation of the complete package, since their old updater has no default URL. Clients with the existing update address already configured can upgrade normally.
