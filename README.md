# SRT Cleaner

A small portable Windows app that strips injected promo and credit cues from subtitle files (`.srt .sub .ass .ssa .vtt`). Point it at a movie library, check the preview, press Clean.

What it removes:

- Release-site injections: "Downloaded from YTS.BZ", "Official YIFY movies site: …", RARBG, OpenSubtitles and similar.
- Adverts: "Advertise your product…", betting sites, Telegram links, "Use promo code…".
- Credit lines: "Subtitles by …", "Translated by …", "Captions by VITAC", "Closed Captions: …".
- Streaming-service info cards at the end of a film: "More information at www.wannatalkaboutit.com" in any language.

Timecodes are never touched. Only whole cues are removed, and `.srt` cue numbers are renumbered afterwards.

## Using it

1. **Folders** — add a folder, single files, a network share (Network / NAS…), paste a path, or drag and drop.
2. **Options** — include subfolders; overwrite the originals or write `name.clean.srt` copies; optionally keep a `.bak` backup. Older backups and copies with other content are never replaced; the new one gets a number. **Skip unchanged files** (on by default) does not read files again where the last scan found nothing, as long as their size and date are the same; untick it to check everything. **Skip folders…** lists folders that are never scanned: a name (`backup-cold`) counts everywhere, a full path is one folder with everything in it.
3. **Scan & preview** — nothing is changed yet. Ticked rows are promo and will be removed. Yellow rows are "check" rows: they look suspicious (a link, a domain, a possible credit) but are only removed if you tick them. Double-click a row to show the file in Explorer.
4. **Clean** — removes the ticked cues. Each row turns into "removed ✓" and the full report is on the Log tab.
5. **Undo…** — if something was removed that should have stayed, pick the clean and the files, and they get back exactly what they held before. A file that changed after that clean is left alone. Works for cleans with "Overwrite originals"; the last 20 cleans are kept (up to 300 MB, the newest always). A file that was cleaned twice is restored by undoing the newest clean first.

### Your own rules

Right-click a row in the preview:

- **Always remove lines like this…** — every cue containing that text is ticked as promo from now on, anywhere in a file.
- **Never flag lines like this…** — cues containing that text are no longer listed.

The app proposes the text and you can shorten it to the part that never changes, such as a site name. Rules go into `rules.txt` next to the exe and can be edited by hand:

```
remove: wannatalkaboutit.com
keep: www.rickandmorty.com
```

Upper and lower case are ignored, also for Turkish İ/i and I/ı. `keep` wins over `remove`, and both win over the built-in rules. The file is re-read at every scan.

The app is portable: `settings.json`, `rules.txt`, `checked.tsv` (the list of unchanged files; safe to delete), `undo\` (the originals for Undo; safe to delete), `srtclean.log` and `srtclean-crash.log` are kept next to the exe. Nothing is installed and nothing is written elsewhere, unless the exe's folder is read-only (then `%APPDATA%\SRT Cleaner` is used).

### What is skipped

- NAS housekeeping folders (`@eaDir`, `#recycle`, `#snapshot`), hidden and system files, macOS `._` files.
- The app's own `*.clean.*` copies and `.bak` backups.
- Binary files and files over 20 MB.

### Safety

- A file that changed since the scan is refused; scan again.
- With "Overwrite originals" the original is saved for Undo first. If that is not possible, for example because the disk is full, the subtitle is not changed.
- Read-only files are refused, never unlocked.
- The cleaned text is read back before it replaces the original; if it is not exactly the original minus the ticked cues, the file is left alone.
- A save that failed because of the network, a lock or a full disk can be retried with Clean; nothing was changed.
- Saving writes a temp file and swaps it in. If the share refuses the swap, the original is moved aside and restored on failure.
- Encoding, line endings and blank lines stay exactly as they were: UTF-16, UTF-8 with or without a BOM, and 8-bit files (cp1254 Turkish and similar). A file that cannot be written back exactly is refused.
- A very long cue, or one that also holds other text after a blank line, is shown as a check row and never ticked for you.

## How cues are judged

Rules live in [`rules.go`](rules.go); the tests lock in every case.

| Kind | Example | Result |
|---|---|---|
| Site names, betting | `YTS.BZ`, `OpenSubtitles`, `1xBet` | promo anywhere |
| Promo codes, Bet365 | `Use promo code X at www.…` | promo only with a link; otherwise a check row, because people in films say this too |
| Advert phrases, "downloaded from", Telegram | `Downloaded from YTS.BZ` | promo only with a link or known site in the cue, otherwise a check row |
| Subtitle/caption credit with "by" and a name | `Subtitles by X`, `Captions by VITAC` | promo anywhere; "Subtitles by the way" is kept |
| Translator/encoder credit | `Translated by X`, `Ripped by X` | promo in the first 10 cues or the last 10%; check row mid-film |
| Credit label with a colon | `Subtitles: Arigon` | promo in the first 10 cues or the last 10% of the file (at least 15 cues); check row mid-film |
| Translator credit in other languages | `Traduction : X`, `Перевод: X`, `Çeviren: X` | promo in the first 10 cues or the last 10%; check row mid-film |
| "More information at" + link | `MÁS INFORMACIÓN EN WWW.…COM.` | promo near the start or end; check row mid-film |
| A line that is only a website, or dialogue with a domain | `www.rickandmorty.com.` | check row only, never removed automatically |
| An e-mail address in dialogue | `Write to info@example.com` | not flagged |

## Building

Go 1.26 (releases are built with 1.26.12), from Linux or Windows:

```
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -s -w" -o SRT-Cleaner.exe .
go test .
```

On Linux or macOS a plain `go build` gives a command-line version for quick checks:

```
srt-cleaner [-apply] [-copies] [-bak] folder-or-file ...
```

The icon and manifest are compiled into `rsrc_windows_amd64.syso`. To regenerate:

```
go install github.com/akavel/rsrc@latest
rsrc -manifest srtclean.manifest -ico icon.ico -arch amd64 -o rsrc_windows_amd64.syso
```

The sample-file tests use real subtitle files, which are not in this repository. Put your own in `testdata/samples/` or set `SRTCLEAN_SAMPLES` to a folder; the tests skip when there are none.

Built with [lxn/walk](https://github.com/lxn/walk).
