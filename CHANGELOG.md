# Changelog

## 0.3 (2026-12-14)

Rules
- Streaming-service info cards are now removed: any cue pointing to `wannatalkaboutit.com`, and "More information at www…" lines in English, Spanish, Portuguese, French, German, Italian, Dutch, Scandinavian languages, Polish, Czech and Turkish. The generic "more information" form is only removed near the start or end of a file; mid-film it stays a yellow check row.

App
- Fully portable: `settings.json`, `srtclean.log` and `srtclean-crash.log` always live next to the exe. `%APPDATA%\SRT Cleaner` is used only when the exe's folder is read-only. Settings from a v0.2 install are picked up on first start. `portable.txt` is no longer needed.
- Only one copy of the app runs at a time. Starting it again brings the open window to the front.
- After cleaning, the app stays on the Preview tab and the header says what was done ("Done: 12 cue(s) removed from 6 file(s)"). Finished rows are unticked and greyed, so the boxes match the count.
- Pressing Scan with no folder added now says so above the table and puts the cursor in the path box, not only in the status bar.
- The scan summary names what was skipped and why, e.g. `1 skipped (empty.srt: no subtitle cues recognised)`.

Internals
- Settings are saved through a temp file; a damaged `settings.json` falls back to defaults.
- `NetShareEnum` results are read without pointer arithmetic (`go vet` is clean for Windows).
- The command-line build takes `-bak`; backups are off by default, like the GUI.
- Sample-file tests read `testdata/samples` or `$SRTCLEAN_SAMPLES` and skip when empty.
- GitHub Actions: gofmt, vet, tests and a Windows build on every push.

## 0.2

Full rebuild in Go + lxn/walk after the v0.1 source was lost: preview table with ticked promo rows and yellow check rows, network share browser, overwrite or `.clean` copies, safe save, UTF-16 handling, crash safety net.
