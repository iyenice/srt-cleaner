# Changelog

## 1.2.2 (2026-12-22)

Fixed
- "Join the Telegram group." said in a film was removed. A Telegram line is now only removed with a link, an @name or "our/my channel"; otherwise it is a check row.
- One wrong byte in a UTF-8 file made the app read the whole file as old 8-bit text (since 1.2.0): letters outside English were shown wrongly and credits with such letters were missed.
- Picture subtitles (VobSub `.sub`, often several MB each) were read completely on every scan only to be skipped. Now the first 4 bytes are enough.

Faster
- About 35% less memory is allocated during a scan, and it is slightly faster (about 7% with one worker on a benchmark of 2,000 files).

All files are read once more after this update, because the detection changed.

## 1.2.1 (2026-12-22)

Dialogue that was removed and is now kept
- Anywhere in a film: "I lost two hundred quid on Bet365.", "Downloaded from the company site, www…", "Official government site: www…".
- At the start or end: a credit label in another language with an everyday answer or a language ("Çeviri: Hayır", "Altyazı: Türkçe", "Untertitel: Deutsch"), spoken promo codes, "Encoded: Eyes Only", and sentences that run over several cues ("translated by monks"). Those that may still be an advert are check rows.

Finds more
- Turkish, French, Danish, Swedish, Portuguese, Greek and Croatian credits that were missed ("Çeviri ve Düzenleme: X", "Altyazı çevirmeni: X", "Çeviren" with the name on the next line).
- More subtitle sites (Subdivx, Legendas.tv, Subspedia, SubCentral, NapiProjekt and others) and "Join @x on Telegram".
- On the 286-line test set: 97 of 110 adverts removed (was 74), no dialogue line removed. The set was known when these rules were written, so this is not an independent score. On 31,338 real cues, all judged as if they stood at the start of a film, only the 20 real promo cues matched.

Fixed
- `settings.json` saved by Notepad with a byte-order mark or as UTF-16 is read; before, the folder list was lost.
- A `settings.json` that is locked or cannot be read is never overwritten with the defaults, and a damaged one is reported in the window.
- Adding many files at once saves the list once instead of once per file.
- A typed relative path is stored as a full path.

All files are read once more after this update, because the detection changed.

## 1.2.0 (2026-12-22)

New
- **Undo…** puts files back exactly as they were before a clean. The original is saved next to the app, and flushed to disk, before a subtitle is replaced; if that fails, the subtitle is not changed. A file that was changed after the clean is never overwritten by an undo. The last 20 cleans are kept, up to 300 MB; the newest always stays.
- **Skip folders…** for folders that are never scanned, by name or by full path. The Log tab names the folders that were left out, and entries that matched nothing.

Detection
- Turkish 8-bit files (Windows-1254): "Çeviren: …" and similar credits were missed and shown with wrong letters. The file itself keeps its encoding.
- Adverts for Turkish subtitle sites, "enter code … at www…" adverts, and adverts hidden with invisible characters are found.
- "Do you want subtitles for any video?" adverts are removed again; since 1.1.1 they were only check rows.

Faster
- About 35 to 40% faster on a benchmark of 2,000 files, with the same results.
- Large previews need less memory: a row no longer keeps its whole file in memory.

Fixed
- A damaged `settings.json` is kept as `settings.json.damaged` instead of being overwritten.

All files are read once more after this update, because the detection changed.

## 1.1.2 (2026-12-22)

- "Keep a .bak backup": when an older `.bak` with other content is there, it stays and the current file is backed up as `name.srt.2.bak` (then `.3.bak`, …). Before, no new backup was made.
- "Cleaned copies": an existing `name.clean.srt` with other content (your own edits, for example) stays and the new copy is `name.clean-2.srt`. Before, it was replaced. The Log tab names the copy.

## 1.1.1 (2026-12-22)

From an independent audit of the whole app.

Dialogue that was removed and is now kept
- Lines that only mention an advert word: "I sent a telegram across the Channel.", "This is the official crime scene site: stay back.", "Subs by Norway, sir.", "Encoded: attack at dawn.", "Is it on RARBG?" (since 0.3 or 0.4), and everyday words after the credit labels added in 1.1.0.
- A cue that holds an advert and a line of dialogue is now a check row; before, the whole cue was removed.
- Credits need a proper name. Names in scripts without capitals (Arabic, Hebrew, Chinese) and nicknames after foreign labels are check rows.

Your own rules
- `rules.txt` saved as UTF-16 ("Unicode" in Notepad) is read; before, all rules were silently ignored.
- If `rules.txt` cannot be read, the scan does not start. Lines that are no usable rule are named in the Log tab.
- A "remove" rule for text that one of your "keep" rules protects is refused with an explanation, instead of doing nothing.
- A menu opened from the keyboard uses the selected row, not the row of an earlier right-click.

Other
- Files with old Mac line endings (CR only) are reported as skipped, not counted as clean.
- Settings and rules are flushed to disk before they replace the old file.
- Windows system libraries are only loaded from the system folder.
- GitHub also runs the tests on Windows. New tests for gaps found by breaking the code on purpose.

## 1.1.0 (2026-12-22)

Detection
- Translator and subtitle credits in about 30 languages ("Traduction : X", "Vertaald door X", "Перевод: X", "Çeviren: X"), at the start or end of a file only, and only when the cue holds nothing but the credit and a name. With the name in small letters after "by" it is shown as a check row.
- Fixed: Spanish and Portuguese lines such as "Traducido por mi hermana." at the start or end of a film were removed.
- "Translated by …" and "Use promo code …" followed by ordinary speech ("it's half off") are kept.
- On the 286-line holdout: 74 of 110 adverts removed (was 60), still no dialogue line removed. The holdout results were known when these rules were written, so this is no longer an independent score. On 31,338 real cues, all judged as if they stood at the start of a film, only the 20 real promo cues matched.

Fixed
- Starting a new version while an old one is open now says so, instead of doing nothing.
- Stop no longer waits for a file on a share that has stopped answering, and "Stopping …" stays visible.

## 1.0.3 (2026-12-22)

- Network / NAS: the first share or folder is no longer selected for you, so "Add selected" cannot add the wrong one. The window shows the full path that will be added.
- The status line shows the full path of the folder or file being read, not only the part below the folder you added.

## 1.0.2 (2026-12-21)

- Progress from the first second: while folders are being listed the bar moves and the status line shows the folders and subtitles found so far, a running clock and the current folder. Scanning and cleaning show the count, percentage and clock. Before, a large share showed only "Listing subtitle files …" until the listing was finished.
- Listing a large share is faster: eight folders are read at the same time. Stop takes effect at once, also when the share is slow to answer.
- New option "Skip unchanged files" (on by default): files where a scan found nothing are remembered with their size and date in `checked.tsv` next to the exe, and are not read again until either changes. Files with something to remove or check are always listed again. A change to your rules or an update to the detection checks everything again.
- The window no longer grows when the headline above the preview is long.

## 1.0.1 (2026-12-21)

Fixed
- A rule added from the preview ("Always remove lines like this…") now passes the same safety checks as a scan. Before, it also ticked rows that hold other text after a blank line or a second cue, and very broad rules, so Clean could have removed dialogue.
- Adding a rule no longer ticks rows again that you had unticked.
- A cue longer than 2,000 characters is shown as a check row and never ticked, because only its start is judged.
- Your own rules ignore case for the Turkish I/ı as well: "altyazı" matches "ALTYAZI".
- Stop pressed while the folders are still being listed is now reported as stopped, instead of "nothing to remove" or a wrong total.

Faster
- Several files are read at the same time (4 to 8), and judging a cue takes about half the time. 2,000 files (194 MB) on a 2-core test machine: 3.7 s instead of 11.4 s. Results are identical to 1.0.0. Cleaning still handles one file at a time.

## 1.0.0 (2026-12-15)

First stable release. Same app as 0.4.2, with the version number set to 1.0.0.

## 0.4.2 (2026-12-15)

From the engineering audit and the Windows qualification of 15 Dec 2026.

Found in Windows testing
- A new copy of the app no longer takes the folder list from an old install's settings in `%APPDATA%\SRT Cleaner`. It still takes the servers and options, but it never opens with a library already lined up.
- After Stop, the status line and the header above the preview now say that the scan or clean was stopped and how far it got ("Scan STOPPED after 1388 of 10000 files…", "Clean STOPPED: 546 of 4284 file(s) handled, the other 3738 untouched…").
- After a scan or clean, keyboard focus moves to the next step (Clean, or Scan) instead of the top of the window.
- Shorter status line: zero counts are left out, so it fits a small window. The full text is in its tooltip and in the Log tab.

Encoding (approved change)
- Files are cleaned by cutting the removed cues out of the original text. UTF-16 LE/BE (with or without BOM), the UTF-8 BOM, 8-bit code pages, line endings, blank lines and other formatting stay exactly as they were. UTF-16 is no longer converted to UTF-8.
- A file that cannot be reproduced byte for byte is refused with an explanation. Files with nothing to remove are never rewritten.

Build
- Built with Go 1.26.12 (Go 1.24 no longer gets security fixes).

Detection (precision first: leaving an advert beats deleting dialogue)
- Weak advert phrases ("downloaded from", "watch movies online", "become a VIP member", "advertise your product") only count as promo next to a link or a known subtitle/torrent site; without one they are yellow check rows.
- "Official … site" needs the colon of the real YIFY line. "Telegram" needs a handle, a t.me link or a channel. "Open subtitles" and "titlovi" need the site name, not the plain words.
- Credit lines need a name after "by": "Encoded by the Enigma machine", "Subtitles by the way…", "Translated by whom?" are kept. Translator and encoder credits ("Translated by", "Ripped by", "Corrections by"…) and "promo code" only count at the start or end of a file.
- Added credit labels in other languages (Altyazı:, Çeviri:, Untertitel:, Sous-titres :, Subtítulos por, Prijevod: …), start or end of a file only. "Captioning made possible / sponsored by" is now recognised.
- Labelled corpus in `testdata/corpus.tsv` (62 promo, 70 dialogue lines) with an accuracy test that fails if any dialogue line would be removed.

Safety
- Before a file is replaced, the cleaned text is read back and must hold exactly the unticked cues with unchanged timing and text, or the file is left alone.
- The new file is flushed to disk before it replaces the original.
- Read-only files are no longer overwritten; they are refused with a message (writing `.clean` copies still works).
- A save that failed for a reason a retry can fix (network, lock, full disk) leaves its rows ticked and red: press Clean again. A file that changed since the scan, is read-only or failed the safety check stays locked until a new scan.
- Leftover `.srtclean-tmp` / `.srtclean-old` files from an interrupted save are listed in the scan log. Linked files are not scanned.
- One of your own "remove" rules that hits more than 5 lines (or 5% of a file) is shown but not ticked in that file.

Other
- Scanning is about 12x faster and no longer keeps whole files in memory for the preview (10,000 files: 69 s and 18 MB instead of about 14 min and 1 GB on the test machine).
- Right-clicking empty space in the preview no longer applies to the last selected row.
- `srtclean.log` is moved to `srtclean.old.log` when it passes 8 MB.
- GitHub build runs `govulncheck`.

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
