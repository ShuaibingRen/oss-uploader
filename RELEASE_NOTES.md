New tasks have an editable destination suffix. The source folder name is the default. The full OSS address updates as the suffix changes, and tasks store the final destination for upload and verification.

The profile field appears only when a named ossutil profile is available and no GUI account has been saved. Existing tasks keep their saved profile.

Size mismatches now have a separate replacement action. The file list shows relative paths and both byte counts. All rows start unchecked. After confirmation the app rechecks the selected objects, replaces the ones that still have the displayed remote size, and verifies the batch again. Automatic upload and repair only fill missing files.

Windows native control tests cover unchecked defaults and explicit checkbox selection. Transfer tests cover both ossutil versions, changed objects after confirmation, and persistence of a custom destination suffix.
