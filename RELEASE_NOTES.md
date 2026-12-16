The Windows ZIP now contains OssUploader.exe as its only GUI entry point. HuabioUploader.exe is no longer packaged. Starting the new app removes a leftover HuabioUploader.exe in the same installation directory when it is not the running executable; locked or inaccessible files produce a cleanup message. Update old shortcuts to point to OssUploader.exe.

Check for updates now immediately opens the public download page in the default browser. It requires no OSS account and no confirmation dialog. Downloads and installation are handled by the user through the browser: close the app, replace OssUploader.exe in the original software directory, and reopen it. The account dialog no longer asks for an update source.

The download page provides the full Windows package and a smaller executable download for existing installations. Keep ossutil.exe and the ossutil-1.7.19 directory when replacing only the GUI executable. Account credentials, tasks, checkpoints, log retention and the OssUploader data-directory migration remain available.

Signed versioned aliases and manifests remain published for clients using the older automatic updater. Packaging validation rejects the obsolete unversioned launcher, and deployment validates the live download page and legacy update compatibility.
