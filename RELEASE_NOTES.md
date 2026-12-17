A new “补传缺失文件” button becomes available after verification finds missing files in the selected task. Previously verified tasks still open in read-only recheck mode.

A scrollable confirmation window lists missing paths and size differences. The repair checks the confirmed paths again and uploads files that are still missing. It then rechecks the batch and reports remaining differences in diff.json. Pause other writes to the same OSS destination during repair.

Integration tests use both bundled ossutil versions with list and upload permissions. They cover cancellation, an object reappearing after the preview, a new missing file outside the confirmed list, unchanged size-mismatched objects, and a successful recheck.
