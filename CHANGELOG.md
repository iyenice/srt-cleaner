# Changelog

## 0.4.1 (2026-12-15)

Fixes from a full code review:
- French "plus d'informations sur www…" info cards were not recognised (the rule expected a space after the apostrophe). Both ' and ’ now work.
- Turkish upper-case cards ("DAHA FAZLA BİLGİ İÇİN WWW…") were not recognised: Go's case-insensitive matching does not treat İ/ı as i. Text is now folded before the built-in rules run.
- Text after a blank line inside a cue is now part of that cue. Before, removing such a promo cue left its second half in the file as loose text, and that text was never checked.
- The preview table checks row numbers before reading a row, like the folder list already did, so a stale row request after a refresh cannot crash the app.
- Removed a check in the rule dialog that could never trigger.

## 0.4 (2026-12-14)

- Your own rules: right-click a row in the preview and choose "Always remove lines like this…" or "Never flag lines like this…". The app proposes the text (the site name for link rows, otherwise the whole line) and you can shorten it before saving.
- Rules are saved in `rules.txt` next to the exe, one per line (`remove: text` / `keep: text`), and can be edited by hand ("Open my rules" in the same menu). The file is re-read at every scan.
- `keep` wins over `remove`, and both win over the built-in rules. A `remove` rule applies anywhere in a file. Text shorter than 4 characters is refused.
- The open preview is updated straight away; lines that were not listed need a new scan.
- An e-mail address in dialogue or on-screen text (`BlackVoices@gmail.com`) is no longer listed as a check row. In the library's log about 40 of 63 check rows were such addresses, none of them promo. Adverts and credits that contain an address are still removed by their own rules.
- Exe icon rebuilt with plain bitmap images for the small sizes.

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
