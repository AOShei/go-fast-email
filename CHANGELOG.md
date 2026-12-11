# Changelog

## Unreleased

- **Pins go-fast-core v0.7.1 (from v0.7.0); the output is unchanged.** v0.7.1 changes only the XML scanner (`xmlscan`, a new option `DeepNames`), which this library does not use.
  - Over every file of the shared corpus, those this library does not read too (10,313 dev files, 3,414 held-out), the command's JSON against the main branch, 0 files missing: every file byte for byte the same, exit statuses and messages too (the held-out files by hash).
- **Pins go-fast-core v0.7.0 (from v0.6.6): reading allocates a little less, and the output is unchanged.** v0.7.0 makes `Location.Chars` and `CharsLength` `uint32`, not `int64`, so that a `Block` is 248 bytes again, not 256: an object of more than 512 bytes that holds pointers carries an 8-byte header inside its size class, so from 256 bytes every array of a `[]Block` grown by append from 3 blocks up took the next size class (go-fast-core: 10 to 20 percent more bytes for such arrays). This library does not name the two fields; the JSON and schema 0.4 are unchanged. Measured with one worker, the collector held off, each file's least of 15 readings (5 rounds of 3; a round of 3 alone varied by up to a few percent from one run to the next), in MB of 10^6 bytes: over the shared corpus's 256 development email files, 54.71 MB allocated where it was 54.97 (0.5% less; 156 files less, 1 more), and the same number of allocations. Over the shared corpus's email files (eml, mbox, msg, ics, vcf: 256 development, 80 held out), JSON with default options, against the main branch: byte for byte the same, exit statuses and messages too, the held-out files compared by hash.
- **Pins go-fast-core v0.6.6 (from v0.6.4); the output is unchanged.** v0.6.6 declares the fields of `Block`, `Span` and `Part` in the order that leaves the least padding: a `Block` takes 256 bytes (248 with v0.6.4; v0.6.5's `Location.PageLabel`, a string this library does not fill, made it 264), a `Span` 56 where it took 64, and a `Part` 112 where it took 120. core's `AppendJSON` and `JSONWriter`, which the command writes with, write the keys in the order of the schema as before; `encoding/json` on a document now gives the same keys and values in another order. v0.6.6 also adds the stored kind `master`, which this library does not give. Over the shared corpus's email files (256 development, 80 held out: eml, mbox, msg, ics, vcf), JSON with default options, against the main branch: byte for byte the same, exit statuses and messages too, the held-out files compared by hash.
- **A large message is no longer held beside what is made of it.** A message's bytes were held until the whole message was read, beside its text, its decoded parts and, in the command, its JSON. Now a message of more than 8 MiB (a smaller one is read into a buffer reused from one message to the next, as before) is let go as soon as nothing still to be read is in it: a multipart body lets go of each part as it reads it (its epilogue's text is made first, its note still added after the parts), a part's body as written is kept only while a text body's blocks are given their places through it (one in quoted-printable or base64, or in a character set other than UTF-8), and the bytes a part was decoded from (base64 or quoted-printable) are not held while the decoded part is handed on. Text that needs no cleaning is no longer copied to be cleaned (`internal/clean.TextN` returns it as it is). In the command, the HTML, text, CSV and other bodies handed to go-fast-html are no longer held while it reads its own copy (they were, for a second reading with `-charset` that is needed only where `-charset` is given), and the JSON of an input of more than 1 MiB is written a part at a time with go-fast-core's `JSONWriter`, the bytes `AppendJSON` gives, never held whole; a smaller input's JSON is made in a reused buffer as before. Every place (`Loc`), stored note (preamble, epilogue), embedded document and owned buffer handed on (`OwnedBytes`) is as before; no option keeps or returns a message's bytes.
- **What it saves**, the command on one message of about 100 MiB, peak heap (the heap's objects, in use or not yet collected, sampled every 0.1 ms) and peak resident size, median of 5 runs, `GOMAXPROCS=2`, Go's default `GOGC`, v0.12.0 then this change. Text output: a plain text body in English (ASCII) 702.4 to 428.0 MiB of heap and 719.1 to 556.3 MiB resident; in French (UTF-8) 598.7 to 544.5 and 728.8 to 605.0 MiB; 75 MiB of text in a base64 attachment (read by go-fast-html) 521.4 to 312.4 and 586.4 to 391.5 MiB; an attached message with a plain text body 702.4 to 428.0 and 715.3 to 556.5 MiB; an HTML body (go-fast-html's memory is most of it) 1,741.8 to 1,534.4 and 1,936.3 to 1,797.4 MiB. JSON output: 788.5 to 428.1 and 921.6 to 556.3 MiB (English), 878.4 to 544.5 and 933.0 to 604.4 MiB (French), 762.1 to 312.4 and 823.2 to 349.2 MiB (base64 attachment), 788.5 to 428.1 and 918.9 to 556.2 MiB (attached message), 1,895.0 to 1,534.4 and 2,182.6 to 1,797.8 MiB (HTML). Markdown is as text to within 3 MiB, but for the base64 attachment's resident size with this change (347.8 MiB) and the HTML body (1,634.4 to 1,644.3 MiB of heap, 1,893.7 to 1,838.8 MiB resident), which vary from run to run. At 10 MiB, the English body's text output 69.0 to 44.6 MiB of heap and 81.7 to 66.1 MiB resident, its JSON 103.6 to 44.6 and 119.7 to 66.2 MiB. The library alone (`ExtractFile` and `WriteText`, no child extractor) on the English body of 100 MiB: 702.4 to 333.3 MiB of heap, 717.2 to 556.6 MiB resident. On the benchmark's 7,551 messages (56 MB) nothing changes: median peak resident size of 10 runs 22.0 and 22.4 MB with one worker, 45.0 and 42.9 MB with 24. The README gives these figures.
- `TestMessageBytesReleased` (messages of 32 MiB whose last part, a base64 attachment, is handed to the child extractor, which measures the live heap: after a base64 attachment of 32 MiB, after a text body of 32 MiB, and the same in an attached message; 74.7, 65.4 and 65.4 MiB held with v0.12.0, against a bound of 40 MiB; now 32.0, 33.4 and 33.4 MiB), `TestJSONWrittenInPieces` (the command's JSON of a message of 32 MiB, with and without `-children=separate`: with v0.12.0, 71.9 MiB held when it is written, in one write of 33,247 KiB; now 33.5 MiB held, and no write over 55 KiB), `TestTextNotCopied`. The first two measure the live heap after a collection, so they are not flaky: 60 runs each, and 50 under the race detector, all passed.
- Output unchanged: over the corpus's 256 development and 80 held-out email files (eml, mbox, msg, ics, vcf), the command's JSON, Markdown with `-loc-markers`, text, and JSON with `-children=separate`, with the exit status, are byte for byte the same as v0.12.0's (held-out files compared by hash only); the same over the benchmark's 7,551 messages in JSON, Markdown and text, and over the synthetic messages measured.
- Cost, instructions counted in process (collector off, `GOMAXPROCS=1`, least of 5 runs): over the 7,551 messages, the library and text -0.07%, the command -0.02% (JSON), -0.03% (Markdown), -0.02% (text); over the 256 development files -0.33% to +0.01%; over the synthetic messages of 1 and 10 MiB -0.33% to -0.01%. Runs varied by up to 0.47%.

## v0.12.0 (2026-12-10)

- **Pins go-fast-core v0.6.4 (from v0.5.0); the command pins go-fast-html v0.16.0 (from v0.15.0) and go-fast-rtf v0.12.0 (from v0.11.0).** Of what core changed between them, this library uses none of the XML scanner (`xmlscan`), the package reader (`opc`), `charset.Reader`, `headercode` or the new `fieldcode` kinds; it uses core's writing of JSON and rendering of Markdown and text, which v0.6.0 rebuilt on its `PartWriter` with the same bytes. go-fast-html and go-fast-rtf read the HTML and RTF bodies and attachments the command hands them, and what they now give reaches its output: an HTML body's event handler code (an `on...` attribute) and the code of a `javascript:` or `vbscript:` address are read as text into the stored part, a script only loaded from an address is counted as an outside reference and no longer as active content, and an RTF body's `MACROBUTTON`, `PRINT`, `DATABASE` and `RD` fields, script links and form-field macros are counted. go-fast-html v0.16.0 removes the deprecated constants `WarnNestingFlattened` and `WarnMetadataTruncated`, which the command never named. `TestChildrenActiveContent` (an HTML body with an `onclick` handler and an RTF attachment with a `PRINT` field; neither was given before). Over the corpus's 121 development and 34 held-out eml, mbox and msg files, the command's JSON and Markdown and its exit status are byte for byte the same as on the main branch (held-out files compared by hash only).
- **A bounce's delivery report is read by the library itself.** In a `multipart/report` (RFC 6522), the delivery status (`message/delivery-status`, RFC 3464) and the header of the message returned (`text/rfc822-headers`) went to `Options.Child`, and the command gofastemail, which has no reader for either, listed them with `child.unsupported` (gofast read the status as plain text and the header as a message). Both, and their UTF-8 forms (`message/global-delivery-status`, `message/global-headers`, RFC 6533), are now read by this library with go-fast-core's `rfc822`, with or without a `Child` function, through `ExtractChild` all the same, each into an embedded document of format `eml` with one `message` part, its media type the part's. The header returned is read as a message's header is: the subject the heading, the headers a mail program shows the `headers` block, every field in the metadata (as gofast read it, but for the media type, now `text/rfc822-headers`). The delivery status gives a paragraph for each group of fields (the report's, then each recipient's), one `Name: value` a field, unfolded and decoded as the headers note writes them, its `Loc` the bytes of the group's fields; every field is in `Metadata.Extra`, the values of a name given in several groups joined by `\n`. A line that is not a field is kept as text with what follows it to the next blank line, with `input.repaired` (info). Each part is named on the `Attachments:` line as before. `TestBounceReport`, `TestBounceReportForms`; FuzzExtract has a bounce among its seeds.
- **The same in an Outlook message and in a TNEF stream.** An attachment whose media type (`PR_ATTACH_MIME_TAG`) is `message/delivery-status`, `text/rfc822-headers`, `message/global-delivery-status` or `message/global-headers` still went to `Options.Child` (and, without a `Child` function, was listed with `child.not_extracted`, its data not read). It is now read by this library as the same part of a MIME message is, with or without a `Child` function, through `ExtractChild` all the same: the same document, blocks, `Loc`s (offsets in the attachment's data), metadata and warnings as the same bytes give in a MIME message; its `Source.Origin` is the attachment's, as for any attachment, and it is named on the `Attachments:` line as before. `TestBounceReportMsg` (the four media types in a `.msg`, and a delivery status in a `winmail.dat`).
- The README's status line names the release and the go-fast-core it pins.

## v0.11.0 (2026-12-08)

- **The module moved to `github.com/go-fast-docs/go-fast-email`**, with the repository, which is now in the go-fast-docs organisation. Import it by its new path. Earlier versions stay available under the old path, `github.com/AOShei/go-fast-email`, from the Go module proxy.
- Pins go-fast-core v0.5.0, the same move for core: its types now come from `github.com/go-fast-docs/go-fast-core`, which is why the minor version goes up. The documents the library returns are unchanged.
- The command gofastemail reads what it hands to go-fast-html and go-fast-rtf with v0.15.0 (from v0.11.1) and v0.11.0 (from v0.7.1) of them, at their new paths; what changed between them is in those libraries' changelogs.

## v0.10.5 (2026-12-07)

- **An Outlook attachment met after the text limit is spent is not read.** It is listed, not read, as before, but its data was read all the same, taken from the decode budget and dropped: a `.msg` whose attachments are one stream read it once for each, so that 400 attachments looping on one sector allocated 1,079 MiB under a `MaxTextBytes` of 4 MiB (1,223 MiB under 16 MiB). Now only its size is read, from the compound file's directory, and the attachment is listed with that size as before; nothing is taken from the decode budget for it. That case now allocates 79 MiB (223 MiB under 16 MiB), and the nested Outlook messages sharing one stream 89 MiB rather than 189 MiB (227 rather than 327). Output unchanged for a file read within its limits; where both limits are spent, the decode limit's warning no longer comes from attachments that are not read. `TestMsgAttachmentsAfterTextCut` (200 attachments that are one stream of 1 MiB: 202 MiB allocated before, now 2.7 MiB). **The same holds where there is no child extractor (`Options.Child` nil) or the depth limit is reached**: such an attachment's data was read for a document that only lists it; now its size is read, as above. A picture shown in the body is still read, its block being made of its bytes (unless `ImagesNone`), and a TNEF stream (`winmail.dat`) is read too where there is no child extractor, this library reading it; at the depth limit its first four bytes are read, to list it as `application/ms-tnef` as before. Output unchanged. `TestMsgAttachmentsOnlyListed` (the same 200 attachments: 202 MiB allocated before, now 2.5 MiB with no child extractor and 2.6 MiB at the depth limit). `TestAmplification`'s cases whose attachments carry what the input stands for (nested messages sharing one stream, read deepest first, streams looping on one sector) now have a child extractor, so that the attachments are read.
- **A message embedded in a message is not copied once a level.** A `message/rfc822` part that the child extractor hands back to this library (as go-fast's does) was copied whole into a buffer of its own at every level, while the message it is in held it already: nested eight deep, each with an Outlook message attached, the copies held 26.5 MiB at a `MaxDecodedBytes` of 16 MiB. The embedded message is now read where it is, in the bytes of the message it is in (an 8bit part, through a reader only this library knows, safe as those bytes outlive its reading) or of its decoded part (a base64 or quoted-printable one, through go-fast-core's `BytesOf`): 10.5 MiB. `TestEmbeddedMessageReadInPlace` (three levels of a message of 9 MiB: 27 MiB allocated before, now 9.0 MiB, the outermost message's copy).
- **A property stream the compound file cannot give in full is reported.** go-fast-core's compound file reader refuses a stream that states more bytes than the file has, and reads one whose sectors lie past the file's end as far as it goes; the property was then missing, or cut short, without a word. It is now reported with `input.repaired` (severity error), the code the library gives a compound file whose short streams cannot be read, once per part, naming each stream by its path as the file names it: "a property's stream cannot be read in full (__substg1.0_1000001F: cfb: damaged compound file: a stream of 4294966784 bytes in a file of 4608); what cannot be read is missing", or with several, "401 property streams cannot be read in full, the compound file being damaged; what cannot be read is missing (...)". This holds for the property stream of a message, recipient or attachment too. `TestMsgDamagedStream`; `TestAmplification`'s case of streams stating 4 GiB now checks the warning.
- **`TestAmplification`** (go-fast-core's `limittest`; peak heap, at limits of 4 and 16 MiB): eleven cases, all within the ceiling. A case about the text limit sets `MaxDecodedBytes` to the limit as well. Under the text limit alone (the decode limit at its default), the cases these fixes touch went from 92.1 and 121.6 MiB (nested `message/rfc822` with Outlook attachments) to 47.3 and 75.7 MiB, and from 45.8 and 75.4 MiB (nested Outlook messages sharing one stream) to 42.8 and 62.0 MiB.
- Cost, `BenchmarkExtract`'s three files, instructions per extraction counted in process (collector off, three runs each): the mailbox and the `.eml` the same, the `.msg` 0.2% more (6.115 to 6.126 million: each property stream opened is checked for damage); bytes allocated the same, but for 16 bytes more for each part handed on that is a slice of its message (the `.eml`: 46,654 to 46,670 a run).
- Pins go-fast-core v0.4.9, for `limittest` (tests only).

## v0.10.4 (2026-12-05)

- **A multipart/related message's `start` parameter is read past the 64th parameter** (go-fast-core v0.4.7, whose `rfc822.Used` now lists it): the root is the part it names, where before such a `start` was dropped and the first part was taken as the root, so pictures the root does not show could be taken as shown. `TestRelatedPictures`.
- **A header of encoded words that never end is read faster** (go-fast-core v0.4.8: the search for a word's end stops at the first space): `TestUnendedEncodedWords`, 120,000 such words, takes 0.03 s in the 32-bit build where it took 0.48 s (and 1.05 s, past its 1 s bound, on a slow CI runner); output unchanged.
- Pins go-fast-core v0.4.8.

## v0.10.3 (2026-12-04)

- A `.msg` file whose compound file names a storage or stream with a C1 control character (U+0080 to U+009F) gives no place there, as one with any other control character did: the place broke go-fast-core's `Validate` (the same fault FuzzExtract found in go-fast-msbin). `TestPathControl`.
- Pins go-fast-core v0.4.6: the check is go-fast-core's `PathOK`, the one every library uses, in place of the library's own.

## v0.10.2 (2026-12-04)

- Pins go-fast-core v0.4.5: non-ASCII text is cleaned in whole stretches (French text about a fifth faster to clean, CJK text twice as fast); output unchanged (Markdown and text the same as v0.10.1 over 250 dev files).

## v0.10.1 (2026-12-04)

- **Places in the Markdown and text output** (`-loc-markers`, go-fast-core v0.4.2; the source-traceability audit's fix 4): a line before each block that has a place, its part and its location as the JSON gives it (`<!-- loc body 1 offset=1234 length=310 -->` in Markdown, `[loc ...]` in text), so that a chunk of the rendered text keeps its citation. Off by default. Pins go-fast-core v0.4.2; output otherwise unchanged.

## v0.10.0 (2026-12-03)

- **Every embedded document says where it stands in its message** (`Source.Origin`, go-fast-core v0.4; the source-traceability audit's fix 9): the message's part, and its place there: a MIME part's body as written in the file (`Loc.Offset`/`Length`), an Outlook attachment's storage in the compound file (`Loc.Path`, as `__attach_version1.0_#00000000`). Alternative bodies (an HTML or RTF body of an Outlook message) and a calendar's items give their part. **The block of a picture the message shows names its document** (`Attrs["child"]`, its number among the document's children). Over the shared corpus, every attachment of an `.eml` or `.mbox` has its bytes; output otherwise the same (dev and held-out, held-out run and counted only).
- **The command writes embedded documents as documents of their own with `-children=separate`**: each after its message, its `source.origin` giving its path among the children, its parent's name and its place; JSON one line per document. `TestChildOrigins`, `TestChildrenSeparate`.

## v0.9.0 (2026-12-03)

- **An Outlook message's plain body is placed** (the source-traceability audit's fix 5: `.msg` bodies had no place). Each block of the body has `Loc.Path`, the path of the body's stream in the compound file as the file names it (`__substg1.0_1000001F` for Unicode, `…001E` for 8-bit, under an embedded message's storage where it is one), and `Loc.Offset`/`Length`, its bytes in the stream, taken back through the character set (UTF-16, or the message's code page) and the cleaning with go-fast-core's maps, as a MIME body's are. The stream is read once, as before (`props.strRaw`). A body from a TNEF stream, or one whose mapped decoding is not the text read, or under a storage whose name holds a control character, is not placed. Pins go-fast-core v0.4.0.
- Over the shared corpus: the places decode back to their blocks' words (dev: 133 of 135 placed blocks by a Latin-1 or UTF-16 reading; the 2 others a Big5 body and a C1 control character the cleaning removes, as the check reads them). Output otherwise the same for every `.msg`, `.eml` and `.mbox`, dev and held-out (held-out run and counted only), with and without spans. `TestMsgBodyPlaces`; `FuzzExtract` 200 s (it found the control-character case).

## v0.8.0 (2026-12-03)

- **Every block of an `.eml` or `.mbox` file records its location in the file, `Loc.Offset` and `Loc.Length`** (go-fast-core v0.3.2's maps), so that a passage can be cited by its bytes and shown there. The Message-ID stays the anchor of every block. A block of a text body spans its lines as written: back through the cleaning, the character set and the transfer encoding (a quoted-printable `=E9` is its three bytes; in base64, the characters that hold the block's bits), with quote marks and `format=flowed` soft breaks inside it. The heading spans its `Subject` field, the headers block the fields it shows, a mailbox's headers note its `From ` line to the last field it holds; a picture shown in the message, its part's body; a multipart preamble and epilogue, their bytes. In a mailbox, the offsets are the file's where `>From ` quoting was undone. An Outlook message and a TNEF stream have none (their streams are not bytes of the file in order); an HTML body and other parts handed on are documents of their own, as before. Text otherwise unchanged: over the shared corpus's 336 mail files, JSON with the offsets taken out, and Markdown, are the same as v0.7.2's.
- **Checked by decoding the place back**: for every body block, the bytes at its place, decoded as its part is, hold its words in order, and every header block's place is whole header fields among which are those it shows. Over the shared corpus's dev mail (88 `.eml` and `.mbox` files, 4,900 body blocks: 1,868 quoted-printable, 308 base64, the rest not encoded) and held-out mail (23 files, 306 blocks, run and counted only), no failure; `FuzzPlaces` checks the same on any input (21.7 million inputs) and found one error on the way (a mailbox's `From ` line at the end of the file with no line break was one byte short in the headers note), fixed. `TestBlockPlaces` and `TestMailboxPlaces` check quoted-printable, base64 in a multipart, `format=flowed` quotes in windows-1252, a byte order mark and unquoting.
- **Cost**, the 88 dev mail files in process, one core, collector off, three rounds the same: 6.6% more instructions, 1.1% more bytes allocated. A body's places are found by counting lines where its line breaks are only "\n" and "\r\n" (nearly always), and by stepping through the cleaning otherwise.

## v0.7.2 (2026-12-03)

- **An Outlook item whose details are not read says so** (`input.unread_content`). The details of a calendar item (an appointment, a meeting request, response or cancellation), a task, a contact or a contact list are in named properties, which this library does not read, in an Outlook message (`.msg`) and a TNEF stream (`winmail.dat`) alike: a meeting's time and place were dropped without a word. A message of such a class (`IPM.Appointment`, `IPM.Schedule.Meeting.*`, `IPM.Task`, `IPM.TaskRequest.*`, `IPM.Contact`, `IPM.DistList`, and a recurring meeting's exception, `IPM.OLE.CLASS.{00061055-0000-0000-C000-000000000046}`, and their subclasses) with named properties now has one warning, worded by go-fast-core's `UnreadContentMessage`: "1 calendar item's time and place", "1 task's dates and status", "1 contact's details", "1 contact list's members". Other messages say nothing new: over the shared corpus's 336 mail files, two dev files change, Apache Tika's Outlook contact and task, each by that one warning ("1 contact's details", "1 task's dates and status"), and one held-out file (run and counted only). Reading the named properties waits for real Outlook files (the public corpus has none). `TestOutlookItemDetails` checks both formats.

## v0.7.1 (2026-12-03)

- **An attachment decoded into a buffer of its own is handed to the child extractor as bytes it may keep** (go-fast-core v0.3.1's `OwnedBytes`), so go-fast-pdf reads an attached PDF in place, without a second copy: a base64 or quoted-printable MIME part, a file read out of an Outlook message's compound file, an RTF body decompressed from one, a vCard or iCalendar attachment, and the files of a TNEF stream (winmail.dat) that is itself owned. A part sent 8bit, 7bit or binary is a slice of the message, whose buffer goes back to its pool, and is handed over as before. Measured with a prototype over 1,089 emails each carrying one PDF of go-fast-pdf's tuning set as a base64 attachment: 15.0% fewer bytes allocated (16.2% over the 561 held-out PDFs, run and counted only), time within 1%, output identical, also with released buffers overwritten. `TestOwnedChildren` and `TestOwnedOutlook` check which parts are owned.

- **The command pins go-fast-html v0.11.1 and go-fast-rtf v0.7.1**, which hand their embedded files over the same way.

## v0.7.0 (2026-12-03)

- **Pins go-fast-core v0.3.0 (schema 0.4), go-fast-html v0.11.0 and go-fast-rtf v0.7.0.** The library's own output changes only in `schema_version`. The command reads HTML and Markdown bodies and attachments with go-fast-html, whose code blocks now give their language as `Block.Language` (`"language"` on the block in JSON, where it was `Attrs["language"]`), and RTF ones with go-fast-rtf, which takes 26% less time on the corpus's RTF files.

## v0.6.0 (2026-12-02)

- **Requires Go 1.26** (was 1.25), the oldest Go release still supported, as every module of the series now does (go-fast-core's README, Series conventions: the minimum follows Go's supported releases). CI tests Go 1.26 and the latest stable release.
- **Base64 is decoded and checked in one pass.** A body or a vCard value
  in base64 was decoded by go-fast-core's `rfc822.Base64` and then read
  again by `rfc822.Base64Bad` for characters outside the alphabet (the
  `input.repaired` warning "base64 with characters outside its
  alphabet; they are skipped"). One loop now does both, with a table of
  the kinds of byte; it gives the bytes and the answer the two give
  (`TestDecodeBase64` holds it to them, and a differential fuzz ran 2.9
  million inputs). Measured with the processor's instruction counter,
  library only, one worker, base and head in turns, best of four rounds:
  the 7,551 bench messages take 1.75% fewer instructions, the 16 bench
  mailboxes 2.06% fewer; the corpus's 44 .msg files are unchanged
  (-0.27% best of eight rounds with the collector, +0.01% without it:
  they hold no MIME base64). Allocations and bytes are the same. Over
  the bench messages and mailboxes and the corpus's mail, mailboxes,
  .msg, iCalendar and vCard files (held-out files run and counted
  only), as JSON and Markdown and from the library with and without
  spans, the output and the warnings are byte for byte the same.
- **Pins go-fast-core v0.2.4; base64 is decoded by core's
  `rfc822.Base64Checked`; the command writes JSON with
  `Document.AppendJSON`.** `decodeBase64` and `TestDecodeBase64` are
  gone: core's `rfc822.Base64Checked` is the same single pass (the bytes
  `rfc822.Base64` gives and the answer of `rfc822.Base64Bad`), tested
  there against the two. Library only, with the processor's instruction
  counter in process, one worker, the collector held off, the copy and
  core's function in turns, best of 6 (both on core v0.2.4): the 7,551
  bench messages -0.36%, the 16 bench mailboxes -0.50%, the corpus's
  mail, mailboxes, .msg, iCalendar and vCard files (336) -0.21%. The
  command writes each document's JSON with `AppendJSON` (core's README,
  JSON) in place of a `json.Encoder`, with the same options (no HTML
  escaping; indented by two spaces for one input, one line per document
  for several) and the same newline after each document. The JSON is
  appended to one buffer, reused from one document to the next and let
  go after a document that leaves it larger than 64 MiB: between
  documents the command keeps at most that much, as much as the largest
  JSON written so far (12 MiB, indented, for the largest of the files
  below). The output is the same byte for byte: over the bench messages
  and mailboxes, the corpus's files above and the fixtures (7,903 files,
  held-out files run and counted only), as JSON with one input and with
  several, and as Markdown with one input and with several, standard
  output, standard error and the exit status are those of the command
  before. Measured with the instruction counter over the whole process
  (every thread), the command over the 7,903 files as JSON with
  `GOMAXPROCS=1`, the code before, the code before with only core
  v0.2.4, and this change in turns, best of 5: 19.52 to 14.53 billion
  instructions (-25.6%): core v0.2.4 alone -0.5%, and this change a
  further -25.2%. Peak resident memory, least of 5 runs: 85.5 to 73.4
  MiB, where the runs of one build differ by up to 15 MiB.

## v0.5.0 (2026-12-02)

- **Pins go-fast-core v0.2.3.** The command uses core's
  `Document.Remarks` (the line on standard error naming a document's
  warnings of severity error) and `PointToGofast` (the message of an
  embedded file it does not read names `gofast`) in place of its own
  copies; what it writes is the same.
- **The command's message for an embedded file it does not read names
  `gofast`**: such a file is listed with `child.unsupported`, and the
  message now ends "the command gofast of github.com/AOShei/go-fast reads
  embedded files of every go-fast format", as in every go-fast command.
- **The command pins go-fast-html v0.9.0 and go-fast-rtf v0.5.0** (were
  v0.8.6 and the pseudo-version below). What changes in the HTML, text
  and RTF bodies and attachments it reads is in their changelogs.
- **The command reads an XHTML part as XHTML** (go-fast-html's format
  `xhtml`, new in v0.9.0): a self-closing tag such as `<script/>` or
  `<title/>` closes its element, where read as HTML it swallowed the rest
  of the body.
- **The command reads JSON, YAML, saved web page and subtitle
  attachments** with go-fast-html (E5): `application/json`,
  `application/x-ndjson`, `application/jsonl`, `application/geo+json`;
  `application/yaml`, `application/x-yaml`, `text/yaml`, `text/x-yaml`;
  `multipart/related`, `application/x-mimearchive` (MHTML);
  `application/x-subrip`, `text/srt`, `text/vtt`; and, for an attachment
  of type `application/octet-stream` or none, the extensions `.json`,
  `.jsonl`, `.ndjson`, `.jsonlines`, `.geojson`, `.jsonc`, `.yaml`, `.yml`,
  `.mht`, `.mhtml`, `.srt`, `.vtt`, `.webvtt`. They were listed with
  `child.unsupported`.
- **The command says where other attachments are read.** Every other
  attachment is still listed only (`child.unsupported`); the command's
  documentation and the README now name the umbrella command `gofast` of
  go-fast, which reads mail with attachments of other formats. Library
  commands hand embedded files only to the extractors they already
  import, one way (go-fast-core's README, Dependencies).
- **Pins go-fast-core v0.2.2** (was v0.2.0; v0.2.1 came between). Its
  changes are to packages this library does not use (`oleobject`,
  `xmlscan`, `numbering`, `cfb`) and the stored kind `element_data`.
  Over the shared corpus's mail, mailboxes, Outlook messages, calendars
  and contact lists and the fixtures (336 files, the held-out ones run
  and counted only), as JSON, the output is byte for byte the same. The
  command keeps go-fast-rtf at `v0.4.4-0.20261201180455-11081470ae75`
  and go-fast-html at v0.8.6.
- **Pins go-fast-core v0.2.0 (schema 0.3)** (was v0.1.34). Of its
  changes, these bear on this library: an embedded document at the depth
  limit (`Limits.MaxDepth`) is listed with `limit.exceeded` (error), no
  longer `child.not_extracted`, since reaching a bound is a cut; the
  stored kind `generator` is gone, so the command's `-stored=generator`
  is an unknown kind; documents say `schema_version` 0.3. The command
  pins go-fast-rtf at the pseudo-version
  `v0.4.4-0.20261201180455-11081470ae75`, the merge of its core v0.2.0
  change (go-fast-rtf #33, 1108147), as core's README allows a pin:
  forced, since go-fast-rtf v0.4.3 re-exports `StoredGenerator`, which
  core removed, and no longer builds; it will be replaced by rtf's
  release tag. go-fast-html stays at v0.8.6, which builds with core
  v0.2.0. The command's test of `-stored` no longer uses rtf's
  re-export.
- **The text and decode budgets are worded by core's
  `TextLimitMessage` and `DecodeLimitMessage`**, as in every go-fast
  library: `the limit on text (Limits.MaxTextBytes) was reached; the
  message is cut off there; embedded documents from there on are
  listed, not read` (a calendar or contact list says `the calendar`,
  `the contact list`), where this library wrote `text limit reached`;
  in a mailbox, `...; messages from 12 on are not read`; in an Outlook
  message's recipients, `...; the rest of the recipients are not read`;
  and `the limit on decoded bytes (Limits.MaxDecodedBytes) was reached;
  the rest of the message's parts are listed, not read` (or `the rest
  of the encoded values are not decoded`), where it wrote `decode limit
  reached; ...`. Code and severity (`limit.exceeded`, error) are
  unchanged. This library raises no `input.active_content`.
- **A code is raised once per part**, as core's README now asks of a
  shared code, `limit.exceeded` excepted (one for each bound reached).
  Where events of several kinds give one code, its message names each,
  numbered, and its severity is the highest of theirs: `(1) character
  set "utf-7" is not decoded; bytes outside ASCII are U+FFFD; (2) bytes
  not valid in character set "euc-jp"` is one `text.unmapped_glyphs`,
  where there were two; `input.repaired` alike (a header section ended
  by a line that is not a header, a multipart body with no closing
  boundary, base64 with characters outside its alphabet; in a calendar,
  an unmatched `END`, a missing `END`, lines that are not content
  lines). Every other code was already given once (`input.external_reference`:
  each format has one of its three kinds). The tests check the rule on
  every document they read.
- **`email.component_without_text` is a warning** (was info): the
  properties of a calendar's or card's component with no text are left
  out of the output, and core's README now says content left out is
  never info. `part.no_text` stays info, as core now states it.
- **An unknown transfer encoding is `input.repaired`** (severity
  warning), the code go-fast-html's MHTML gives it: both read MIME with
  core's `rfc822`, and core's README has one code for one event. This
  library raised its own `email.unknown_transfer_encoding`, and the
  constant `WarnUnknownTransferEncoding` is removed. Warning, not info:
  the part is read undecoded, so its text may be wrong. The message:
  `transfer encoding "x-uue" is not base64, quoted-printable, 7bit, 8bit
  or binary; the bytes are taken as they are`, or for several, `3
  transfer encodings that are not ... ("x-one", "x-two", "x-three");
  ...`.
- **The lists of character sets** in the package documentation and the
  README name what core's `charset` decodes: the package documentation
  lacked ISO-8859-2 to 16, KOI8-R and KOI8-U, IBM866 and x-mac-cyrillic,
  and both lacked the DOS code pages 437 and 850 (core v0.1.34). The
  benchmark's `bench/godoc` pins go-fast-email v0.4.3 (was v0.2.1, on
  core v0.1.4).
- Over the corpus with the command's JSON, against main (the
  `schema_version` set aside): no file of `.testdata/bench` (7,567)
  changes; 12 of 256 dev files and 6 of 80 held-out ones do. Dev: two
  Outlook messages whose RTF bodies no longer have a stored `generator`
  part and word their `input.external_reference` with core's helper
  (go-fast-rtf #33); 9 calendars whose `email.component_without_text`
  is a warning; one message whose transfer encoding "8-bit" is now part
  of its one `input.repaired`. Held-out: 2 files by the pins, 1 by one
  warning per code, 3 by the severity. The budgets' wording changes no
  file: none reaches a budget at the default limits. User-space
  instructions of the extracting thread, in process (the library alone,
  embedded documents listed), best of five rounds: within 0.3% of main
  on every set.
- **A message's blocks are anchored at its `Message-ID`** (E1): every
  block of a message has `Loc.Anchor` = the Message-ID without its angle
  brackets, from the header, or an Outlook message's or TNEF stream's
  `PR_INTERNET_MESSAGE_ID` (an Outlook message's transport headers
  otherwise), as a calendar's blocks have the component's UID. Message
  blocks had no `Loc`, so a retrieval hit could not be cited back to its
  message. A TNEF stream's Message-ID is also in `Metadata.Extra`
  (`message-id`), as for `.msg`. An identifier longer than 2,048 bytes
  (a Message-ID or a UID, which is repeated on every block it names) is
  not given, with `limit.exceeded`. Offsets into the decoded part, as
  go-fast-html's MHTML gives, are not: they would need a map back
  through the character set decoding and the cleaning, which go-fast-core's
  `rfc822` and `clean` do not give.
- **A picture of an HTML body has the ID its HTML gives it** (E2): an
  image block's `Image.ID` is `cid:` and the part's `Content-ID`
  (`PR_ATTACH_CONTENT_ID` for an Outlook message), the address the HTML
  body refers to it by, so that a consumer can match it with the picture
  go-fast-html gives in the HTML child, as go-fast-html's MHTML names its
  parts (one longer than 2,048 bytes is `sha256:` and a hash of it, as
  there). It was `sha256-` and a hash of the bytes, unrelated to the
  HTML's; that stays the ID of a picture without a Content-ID, and of one
  whose Content-ID the document gave to other bytes before (in a mailbox,
  where equal IDs must mean equal bytes). The parts of a
  multipart/related body that its HTML root refers to by `cid:` are no
  longer named on the `Attachments:` line (they are still embedded
  documents): a mail program shows them in the page.
- **Every text/plain part that is not an attachment is read with this
  library's text reader** (E8): a text/plain alternative that does not
  give the message's blocks (a second plain alternative, or one inside
  an alternative that does not give them) went to the caller's `Child`,
  so to go-fast-html's plain-text reader, which reads no quotes, no
  signature and no `format=flowed`, and the same text gave other blocks
  as an alternative than as the body. It is now read by this library
  itself, as winmail.dat and attached Outlook messages are, through
  `ExtractChild` (the depth limit and budgets apply), into an embedded
  document of format `txt` with one `body` part: quotes, signature and
  `format=flowed`/`delsp` as in the body. Its blocks have no byte
  offsets, which go-fast-html's reader gives (see E1 for why this
  library gives none). None of the corpus's files has such a part.
- Over the corpus with the command's JSON, against the changes above:
  the Message-ID anchors change 7,561 of 7,567 bench files, 96 of 256
  dev and 28 of 80 held-out (10,924 of the 10,963 messages of the dev
  and bench files have a Message-ID); the pictures change 23 bench files
  and 1 held-out: 78 of 86 pictures in dev and bench have a `cid:` ID,
  71 of them the ID of the picture in the HTML child, and 86 names leave
  the `Attachments:` line of 31 messages; the text alternatives change
  no file. Instructions, as above: +0.1% (anchors), +0.2% (the
  Content-ID read for every part), +0.0% (text alternatives).
- **Names compared without copies** (P-11): a header field's name is
  lowered without a copy where it is lowercase already or one of the
  62 names mail most often has (`Received`, `Content-Type`, ...); the
  storages of an Outlook message are matched by `strings.EqualFold`, not
  by lowering both names; and a property's stream is named with
  lowercase hexadecimal, built without `fmt`, so that core's `cfb`, which
  lowers the name it looks up, needs no copy either. The output is the
  same, byte for byte, for every file of the corpus (256 dev, 80
  held-out, 7,567 bench). User-space instructions of the extracting
  thread, in process, best of three rounds: .eml files (7,551) -0.9%,
  mailboxes (16) -0.8%, the dev set -8.3% (its Outlook messages);
  allocations -8%. Core's `cfb` still lowers each entry's name once when
  it indexes a file (`buildIndex`), which is core's to change.

- **Pins go-fast-core v0.1.34** (was v0.1.31). Its `charset` decodes
  GB18030 as the Encoding Standard does at 20 two-byte pairs where it
  gave characters of the Private Use Area (0xA3A0, the ideographic
  space; vertical forms; eight ideographs), in mail that declares
  GB18030; and the DOS code pages 437 and 850, by their labels (`ibm437`,
  `cp850`, ...) and in RTF bodies that declare them. It has no
  `input.unread_content` to word: this library raises none. Of v0.1.32
  and v0.1.33, `ExternalReferenceMessage` bears on this library (below); `fieldcode`,
  `Image.Href`, rules 8 to 10 and header rows concern formats it does
  not read itself (its HTML and RTF bodies are read by go-fast-html and
  go-fast-rtf).
- **`input.external_reference` counts places**, as core's README counts
  them: each attachment by reference, `message/external-body` part or
  property given by a URI counts, the same path or address twice
  counting twice; it counted distinct values. The first eight distinct
  values are named, then "and others". The count has no bound (it is a
  number; only the names are held), where past 10,000 distinct values it
  said "more than 10000".
- Over the corpus, the command's JSON against main: one dev file of 256
  changes, a card file whose three photos given by a URI include one
  address twice: 3 references where it said 2. No content changes in
  any file (256 dev, 80 held-out, 7,567 others): the mail labelled
  GB2312 or GB18030 holds none of the 20 pairs core v0.1.34 corrects,
  and none declares code page 437 or 850.
- **`input.external_reference` is worded by core's
  `ExternalReferenceMessage`**, as in every go-fast library, with what
  the references are as its detail: `1 reference to a file or address
  outside the document (an attachment's path: "C:\\a.doc"); nothing was
  fetched`, where this library wrote `an attachment refers to a file
  outside the message: "C:\\a.doc"`; several, `2 references to files or
  addresses outside the document (attachments' paths: "C:\\a.doc";
  "C:\\b.doc"); nothing was fetched`. The same for a
  `message/external-body` part (`a part whose content is outside the
  message, access type "URL": ...`) and a calendar's or card's property
  given by a URI (`PHOTO property given by a URI: ...`). The warnings
  given do not change; the numbers are places (above).
- Over the corpus with the command's JSON, against main: of 256 dev files
  one changes, in that wording alone (a card file with two photos given
  by a URI, still 2); none of 80 held-out files and none of 7,567 other
  email files (bench and testdata) changes.

## v0.4.3 (2026-11-30)

- **Pins go-fast-core v0.1.31, go-fast-html v0.8.6 and go-fast-rtf
  v0.4.3** (were v0.1.29, v0.8.5 and v0.4.2). Core v0.1.30 and v0.1.31
  add `Lines.AddTable`, rewrite `clean.Plain` with the same result, and
  keep `Append`'s text off the heap; html v0.8.6 and rtf v0.4.3 are
  their pins of v0.1.31 alone. The command's output does not change.
- Over the corpus with the command's default output, against v0.4.2: no
  dev file (of 10,313) and no held-out file (of 3,414) changes.
  User-space instructions over the 256 dev files (eml, mbox, msg, ics,
  vcf), one command run per file: 1.768 to 1.770 billion against 1.776
  to 1.784 billion, the same within the spread of runs.
- The README's status line gives the release.

## v0.4.2 (2026-11-29)

- **Pins go-fast-core v0.1.29, go-fast-html v0.8.5 and go-fast-rtf
  v0.4.2** (were v0.1.27, v0.8.3 and v0.4.1); not v0.1.28, whose
  `Append` took time in the square of a run's length when cleaning
  removed a character from it. The command's HTML and RTF
  bodies and attachments get their fixes: a line break in hidden text is
  hidden and keeps the space shown before it, and the paragraphs of an
  RTF footnote or comment are joined so that one hidden whole leaves no
  empty line.
- Over the corpus (eml, mbox, msg, ics, vcf; dev and held-out), against
  v0.4.1, in JSON, Markdown, and Markdown without content declared not
  displayed: no file changes. The command takes the same time over the
  256 dev files (0.53 to 0.55 s against 0.52 to 0.56 s of CPU).
- The README's status line gives the release.

## v0.4.1 (2026-11-29)

- **Pins go-fast-core v0.1.27 (was v0.1.13), go-fast-html v0.8.3 (was
  v0.3.0) and go-fast-rtf v0.4.1 (was v0.2.0).** The command reads
  HTML, Markdown and plain text bodies and attachments, and CSV, TSV,
  notebook and EPUB attachments, with go-fast-html, and RTF ones with
  go-fast-rtf, so it gets their releases since: among them core's
  rules for spans (v0.1.26), under which taking a hidden passage's span
  out gives the text the file shows.
- Over the corpus (eml, mbox, msg, ics, vcf; dev and held-out), against
  v0.4.0, in JSON, Markdown, and Markdown without content declared not
  displayed: the same output but for one dev and one held-out file, in
  JSON only, where a warning's message is worded as core words it now
  (a `.msg` in big5: "398 byte sequences are not valid big5 and are read
  as U+FFFD", where it said "appear as U+FFFD"). The command takes the
  same time over the 256 dev files (0.47 to 0.50 s against 0.47 to 0.49
  s of CPU).
- **A correction:** go-fast-core's v0.1.26 changelog counts this library
  in a comparison "with spans on". The command has no flag for spans, so
  that part of the comparison measured nothing; this release's
  comparison is the one above.

## v0.4.0 (2026-11-27)

- **go-fast-core's shared packages** (core v0.1.13, was v0.1.4 in the
  last release): `internal/rfc822` and `internal/charset` moved to its
  `rfc822` (with mail's reading of character sets: US-ASCII text that is
  valid UTF-8 is UTF-8, `utf-16` without a mark is big-endian), character
  sets are decoded by its `charset`, compound files (`.msg`) read by its
  `cfb`, and strings cleaned by its `clean`. New with them:
  - **More character sets are decoded:** KOI8-R, KOI8-U, ISO-8859-2 to
    16, IBM866 and x-mac-cyrillic (they were U+FFFD with
    `text.unmapped_glyphs`), and Big5 has the HKSCS pairs code page 950
    leaves undefined (`big5-hkscs` was read as plain 950).
  - **GBK byte 0x80 is the euro sign** (it was U+FFFD).
  - **A byte 0x80 to 0x9F a single-byte code page leaves undefined** is
    the C1 control of the same value, as the WHATWG Encoding Standard
    has it, which the text conventions remove
    (`text.control_characters_removed`); it was U+FFFD.
  - **Line breaks as in every library:** a form feed, vertical tab, NEL
    (U+0085) or the line and paragraph separators (U+2028, U+2029) is a
    line break; the first three were removed and counted, the last two
    kept.
  The corpus (eml, mbox, msg, ics, vcf; dev and held-out) gives the same
  output but for three files: a dev vCard whose `FBURL` value ends in a
  form feed now ends in a line break, and one held-out ics and one msg.
  Reading takes 8.4 % fewer instructions over the dev files.
- `gofastemail -stored=` also accepts `shape_data` and `linked_data`, the
  stored kinds go-fast-ooxml's Visio drawings use (core v0.1.10).

## v0.3.0 (2026-11-25)

### New

- **Calendars (`.ics`) and contact lists (`.vcf`).** `Extract` reads a
  file that begins, after a byte order mark and white space,
  `BEGIN:VCALENDAR` (or `BEGIN:` and a component a calendar holds, such as
  `VEVENT`) as format `ics` (`text/calendar`) and one that begins
  `BEGIN:VCARD` (perhaps after a group) as format `vcf` (`text/vcard`),
  before the test for a message; `Formats()` lists both. One part of kind `body`: per event,
  to-do, journal entry, free/busy time or availability a heading
  (SUMMARY), a paragraph of details, DESCRIPTION and COMMENT paragraphs,
  Outlook's HTML description and inline attachments as embedded
  documents; per card a heading (FN, else N, else ORG), a paragraph of
  details with TYPE values and Apple's labels, NOTE paragraphs, PHOTO
  and LOGO as images. Every other property is in the attributes of the
  component's first block; every block has the byte offsets it came from
  and the component's UID as its anchor. vCard 2.1 and vCalendar 1.0
  quoted-printable, base64 and CHARSET values are decoded. README:
  "How a calendar maps", "How a contact list maps".
- New warning code `email.component_without_text` (info); new constants
  `MaxComponentDepth` (32), `MaxContentLineBytes` (1 MiB),
  `MaxComponentItems` (100,000), `AttrComponent`.
- **Command:** the directory walk takes `.ics`, `.ifb`, `.vcs`, `.vcf`
  and `.vcard`; attachments of type `text/calendar`, `application/ics`,
  `text/x-vcalendar`, `text/vcard`, `text/x-vcard` and `text/directory`
  (and octet-stream ones with those extensions) are read by this
  library, so an invitation's `text/calendar` alternative is a calendar
  child with its blocks. The part's `charset` parameter is passed on as
  `Extractor.Charset` for that child (the set of values with no `CHARSET`
  of their own).
- **Calendars and contacts, after review:**
  - Every parameter of every property is kept in the attributes, under
    `<property>.<parameter>` (`attendee.partstat`, Apple's
    `x-apple-structured-location.x-address`, vCard 4 `adr.label`);
    repeats joined by `\n`. Not kept: `ENCODING`, `CHARSET`, and TYPE
    values written in a card's details line.
  - A grouped property's key keeps its group (`item1.x-abrelatednames`).
    A property whose key would be `component`, `children`, `cards` or
    `timezones` is under `property.` and its key.
  - The heading is the first non-empty `SUMMARY`.
  - A component whose only text is its HTML description gets its details
    paragraph (`Attachments: (text/html)`) with its attributes and
    `Attrs["children"]`.
  - `N` is split at `;` and `,` before unescaping (`O\,Brien` is
    `O,Brien`).
  - A quoted-printable soft break does not continue onto a `BEGIN:` line
    or the `END:` of an open component (`input.repaired`).
  - A `VCALENDAR` nested in an event counts in the event's
    `MaxComponentItems`; components left open when the file ends inside
    a skipped one are counted as missing their `END`; a control
    character in a component's name is removed before the warning and
    `Attrs["component"]`; TYPE values are collected in linear time.

## v0.2.1 (2026-11-24)

- **go-fast-core v0.1.4** (was v0.1.2): `Document.Text` and `Markdown`
  allocate their result once. The output is unchanged.

### Faster

- **A message's header is read once.** A file was read once to see
  whether it begins with a header field and again for the message; the
  first reading now serves both. Extraction of 7,551 messages takes 5–6%
  less CPU (0.283 to 0.267 s, the mean of six runs with the files in
  memory); within the noise of the whole benchmark run.

- **A message's memory is reused for the next.** The bytes of a message,
  the scratch of its header and the reader that finds the messages of a
  mailbox come from pools and go back when the message is read; the
  body's blocks are built straight into the message's part instead of
  three lists in turn; a paragraph is gathered in one reused buffer; a
  mailbox's `>From ` lines are unquoted in place. On 7,551 messages,
  579 MB allocated becomes 355 MB (312 MB with go-fast-core's next
  `Text`), and with 24 workers the batch takes 0.28–0.30 s instead of
  0.44–0.46 s, for a peak of 35–42 MB instead of 31–35 (three runs each,
  interleaved). One worker: 0.51 s instead of 0.53–0.55 s. Output is byte-identical on
  7,672 messages with three option sets. With `Images: ImagesData`, the
  bytes of a picture are now copied, since they may be the message's.
  The tests run with memory overwritten as it is given back, and fail if
  a document refers to it.

- **Fewer allocations.** A message that begins with a mailbox `From `
  line (as mail exported from a list archive does) no longer takes a
  64 KiB read buffer, nor a mailbox a new one after each message, and the
  values of a header section are copied into one buffer instead of one
  each. On 7,551 messages, 948 MB allocated becomes 670 MB (with the
  reading of the files),
  and with 24 workers the batch takes 0.38 s instead of 0.48 s. Output
  is byte-identical on those messages and the corpus's; a test checks
  that header values sharing a buffer cannot overwrite each other.
- **`GOGC` documented** (README): mail makes a small heap, so Go's
  collector runs very often; `GOGC=200` reads the batch with 24 workers
  in 0.15 s for a peak of 65 MB (32 MB at the default). The choice of
  memory for speed is the user's.

## v0.2.0 (2026-11-23)

The character set of text that declares none is recognised where it is
certain; control characters removed are reported; the command reads more
attachments, with go-fast-html v0.3.0 and go-fast-rtf v0.2.0. (An earlier
version of this file dated these changes v0.1.4; no such version was
tagged.)

- **Text that declares no character set** (a body with no `charset`,
  header text outside encoded words, an Outlook string with no code
  page), or declares US-ASCII, and is not valid UTF-8 was read with its
  bytes outside ASCII as U+FFFD. It is now read in the set its bytes are
  certainly in (Shift_JIS, EUC-KR, GBK, Big5, windows-1251, windows-1252,
  UTF-16 without a byte order mark, or UTF-8 with damaged bytes), with the
  warning `text.encoding_detected` (go-fast-core v0.1.2); where no set is
  certain, as before, with `text.unmapped_glyphs` saying how to give it.
  The detection is go-fast-html v0.3.0's, copied.
- **`Extractor.Charset`** (command: `-charset`): the set of such text,
  used instead of the one recognised. The command also reads with it an
  HTML, text or CSV attachment whose set go-fast-html cannot determine
  (`gofasthtml.ErrEncodingUnknown`), which is otherwise listed with
  `child.unsupported`.
- **`text.control_characters_removed`** (info; go-fast-core v0.1.2).
  Control characters with no meaning as text were removed from bodies and
  header values silently; the message's part now carries the warning with
  the count. Tab and line ends are not counted, nor names (file names,
  message ids). The usual source is the terminal colour codes of build
  logs mailed by CI: in the public corpus, a mailing-list archive has
  messages with hundreds of ESC characters. Requires go-fast-core v0.1.2.

- **go-fast-html v0.3.0** (was v0.1.1) and **go-fast-rtf v0.2.0** (was
  v0.1.1) in the command. Their output-cuts, warning-cap and shared-code
  changes, and go-fast-html's encoding detection, reach the documents of
  bodies and attachments they read.
- **New attachment types** read by go-fast-html: `text/csv` and
  `text/tab-separated-values` (a `header=present` parameter gives the
  first row as a header row), `application/x-ipynb+json` (Jupyter
  notebooks) and `application/epub+zip`. An attachment declared
  `application/octet-stream`, or with no type, is read by these types when
  its name ends in `.csv`, `.tsv`, `.tab`, `.ipynb` or `.epub`.
- **Tests.** The worst-case test's time bound is four times longer under
  the race detector, which made one case pass 10 s on a CI runner.

## v0.1.3 (2026-11-22)

Every fixed bound on what goes into the output is reported with
`limit.exceeded` where it cuts, or raised where ordinary mail reaches it
(the series rule "Bounded input" of go-fast-core's README). Output for
input that reaches no bound is unchanged; no file of the corpus changes.

- A part name, made from the subject, is kept to 4,096 bytes, not 256: a
  subject of 90 Chinese characters is 270 bytes and was cut without a
  word. A longer subject gives a name cut on a character boundary and a
  `limit.exceeded`.
- A URL or path of content outside the message is named in its
  `input.external_reference` warning up to 4,096 bytes, not 1,024; past
  that it is cut with a note in the warning. The text of a warning is not
  output, so the cut is not a `limit.exceeded`.
- A character set name longer than 63 bytes, which is not passed on in
  the media type of an embedded document, is reported with
  `limit.exceeded`.
- An Outlook message's compound file is read with up to 262,144
  directory entries, not 65,536 (a message with 10,000 attachments has
  more than 65,536); a file with more is refused with `ErrLimitExceeded`,
  not as damaged.
- In a mailbox, the `Content-Length` of a message (mboxcl2) is looked for
  in a header up to `MaxHeaderBytes`, not 64 KiB, so that a message with
  a longer header is not split at a `From ` line in its body.
- The README lists every fixed bound: those reported, and those on data
  used only inside the library.

## v0.1.2 (2026-11-22)

Fixed bounds that cut or left out content without saying so now say so,
and warnings that could be given without bound are given once per
message. Outputs for input that reaches none of these bounds are
unchanged.

- Built on go-fast-core v0.1.1: a part or document keeps at most 1,000
  warnings, and the rest are counted in one `warnings.omitted` warning.
- The command reads HTML and RTF with go-fast-html v0.1.1 and go-fast-rtf
  v0.1.1, which report their own fixed bounds the same way.
- An attachment's file name (in a message, an Outlook message or a TNEF
  stream) is kept to 4,096 bytes, not 256; a longer one is cut in the
  middle with its extension kept, and the part has one
  `limit.exceeded` with the number of names cut.
- Past 64 parameters in a header, `boundary`, `charset`, `name`,
  `filename`, `format`, `delsp`, `access-type`, `url` and `site` (and
  their RFC 2231 pieces) are still read, to the end of the header; a
  boundary written after the 64th parameter is no longer reported as a
  multipart body with no boundary. The other parameters past the 64th
  are not read, as before, with no warning: this library does not use
  them. RFC 2231 pieces numbered above 999 of the parameters read are
  counted in a `limit.exceeded`.
- An encoded word left as written because its text is longer than 4,096
  bytes or its character set name longer than 100 bytes is reported with
  `limit.exceeded` and a count; a long run with `=?` all through it is
  one cut word per 4,096 bytes, not one per `=?`. A word that begins in
  such a run is decoded as before. In a header's own Content-Type and
  Content-Disposition, read both as a field and for their parameters,
  each such word is counted once.
- The text of headers is decoded as before, with less work: where the
  end of a word is looked for, what was searched for an earlier `=?` is
  not searched again, and where a `=?` is not a word because whitespace
  comes before any `?=`, the search goes on from the first space or tab
  there (no word can begin before it), not 2 bytes on. The work no longer
  grows with the number of `=?` times the bound.
- The parameters of a header are decoded in a fixed order (the plain
  ones in header order, then the pieced ones of RFC 2231 in theirs), so
  the character sets a grouped warning names are the same from run to
  run (they were in map order).
- A mailbox `From ` line longer than 1,024 bytes (without its line
  break) is cut to its first 1,024 bytes, then made text, and reported
  with `limit.exceeded` giving its length in bytes; an image description
  cut to 4,096 bytes is reported with `limit.exceeded`.
- Outlook messages: the entries past the 65,536th of each property
  stream, whose fixed-length values (dates, code pages, attachment
  methods, recipient types, flags) are not read, are reported with one
  `limit.exceeded` per message and their count over all its streams
  (whole entries only); transport headers cut by `MaxHeaderBytes`
  or by the bound of 10,000 fields are reported as the header of a
  message is. Properties read to `MaxMessageBytes` are one
  `limit.exceeded` per message, with their number and sizes (one per
  property before).
- Where the text budget ends at the list of attachments in the headers
  block, the list is left out with `limit.exceeded`, as wherever else
  the budget ends; it was left out without one.
- A URL or path cut to 1,024 bytes in an `input.external_reference`
  message says so.
- `text.unmapped_glyphs` (one per character set before),
  `email.unknown_transfer_encoding`, `input.repaired` for multipart
  bodies without a boundary, without the boundary found or without a
  closing boundary, `input.external_reference` and `email.alternatives`
  are given once per message for each kind, with the number of distinct
  values and the first eight. Values are told apart by their whole text,
  though named cut. One subject with 5,000 unknown character sets gave 5,000
  warnings; it gives one. A value given once keeps the message it had.
  A grouped warning is rewritten only while it is at its place among the
  part's warnings, so a cap on warnings per part leaves it as written.

## v0.1.1 (2026-11-21)

- The command reads HTML and RTF with go-fast-html v0.1.0 and go-fast-rtf
  v0.1.0, in place of the development commits `bad19e7` and `1e98beb`
  that v0.1.0 was tagged with. Since those commits, both libraries
  changed their documentation, took their stored kinds and note types
  from go-fast-core, and moved their own commands to core's render
  flags. The library package is unchanged: it imports only go-fast-core
  and the standard library.

## v0.1.0 (2026-11-21)

The first version.

- Formats: single messages (`.eml`, RFC 5322 and MIME: encoded words,
  RFC 2231 parameters, base64, quoted-printable, every multipart kind,
  `format=flowed`), mailboxes (`.mbox`: mboxo, mboxrd and mboxcl2, read one
  message at a time), Outlook messages (`.msg`, MS-OXMSG, with compressed
  RTF bodies decompressed) and TNEF streams (`winmail.dat`, MS-OXTNEF, in
  a message or as a file). The format is decided from the bytes.
- Every message is a part of kind `message`: subject heading, shown
  headers, text/plain body as paragraphs, quotes and signature, pictures
  shown in the message as image blocks. HTML and RTF bodies, other
  alternatives, attachments and attached messages are embedded documents,
  handed to `Options.Child`; winmail.dat and Outlook messages attached to
  Outlook messages are read by this library.
- Character sets: UTF-8, US-ASCII, ISO-8859-1, -9, -11, -15, windows-874,
  windows-1250 to 1258, Mac OS Roman, UTF-16 in `.msg`, Shift_JIS, GBK and
  GB2312, EUC-KR, Big5, GB18030, EUC-JP and ISO-2022-JP. Others give
  U+FFFD with `text.unmapped_glyphs`.
- Email declares no display of its own: no `Display` reason is reported.
- Limits: core's `MaxInputBytes`, `MaxDecodedBytes`, `MaxTextBytes`,
  `MaxParts` and `MaxDepth`, and `Extractor.MaxMessageBytes`,
  `MaxHeaderBytes`, `MaxMIMEDepth` and `MaxMIMEParts`.
- `cmd/gofastemail` prints JSON, Markdown or text. Its dispatcher reads
  attached messages with this library, HTML, XHTML, Markdown and plain
  text with go-fast-html, and RTF with go-fast-rtf; flags `-format`, `-o`,
  `-parts`, `-password`, `-max-message-bytes`, `-max-decoded-bytes`,
  `-max-text-bytes`, `-quiet`, `-version` and the shared render flags
  `-furniture`, `-stored[=kinds]`, `-part-markers`,
  `-exclude-display[=reasons]` and `-children`.
- The library imports only go-fast-core and the standard library; the
  command adds go-fast-html and go-fast-rtf.
- Pins: go-fast-core v0.1.0 (schema `0.2`); in the command, go-fast-html
  `bad19e7` and go-fast-rtf `1e98beb` (see `go.mod`).

## Before v0.1.0

### Core v0.1.0

- go-fast-core pinned at its v0.1.0 tag. Nothing changes here: since
  `4499357` core changed documentation, and `TextBudget.Take` now takes a
  negative amount as 0, which this library never passes.

### Core 4499357: closed value sets, shared render flags

- go-fast-core pinned at `4499357`. The roles `headers` and `signature`
  and the note types `headers`, `mime_preamble` and `mime_epilogue` are
  now core's (`gofastcore.RoleHeaders`, `RoleSignature`, `NoteHeaders`,
  `NoteMIMEPreamble`, `NoteMIMEEpilogue`); the constants here are the
  same values.
- Command: the render flags are core's `AddRenderFlags`; their names,
  values and errors are unchanged. `-stored` accepts core's
  `StoredKindNames()`, which now include go-fast-html's and
  go-fast-rtf's kinds.

Changes made while the first version was written, newest first. The pins
named are those of the time.

### Core d4cd8e2

- go-fast-core pinned at `d4cd8e2`: `Validate` now rejects an inferred
  `thematic_break`; this library emits only declared ones and passes.

### Newer go-fast-html and go-fast-rtf in the command

- The command pins go-fast-html `bad19e7` (Big5 with HKSCS, `iframe
  srcdoc` read in place) and go-fast-rtf `1e98beb` (encapsulated-HTML
  review fixes, Word's horizontal line as a declared break, no inferred
  breaks), and takes go-fast-rtf's stored kinds from its exported
  `StoredKindNames` instead of naming them itself.

### GB18030, EUC-JP and ISO-2022-JP

- `internal/charset` decodes GB18030 (with four-byte sequences and
  supplementary characters), EUC-JP (with half-width katakana and JIS X
  0212) and ISO-2022-JP as the WHATWG Encoding Standard's decoders do, in
  headers, encoded words, text/plain bodies and `.msg`/TNEF 8-bit strings
  (code pages 54936, 51932, 50220 to 50222). They gave U+FFFD with a
  warning before.
- Tables `gb18030-2.txt`, `gb18030-4.txt`, `jis0208.txt`, `jis0212.txt`
  and their generator `gen/gen_cjk_extra.py`, from Python's codecs,
  parsed on first use.
- GB18030 0xA8BC is U+1E3F and four-byte pointer 7457 U+E7C7, as the
  Encoding Standard has them (the generated table has them swapped).
- `gbk` and `gb2312` stay on code page 936.
- `FuzzDecodeCJK`.

### Stored kinds

- Pins go-fast-core `ebecf3c`, go-fast-html `af97571`, go-fast-rtf
  `259ac69`.
- `-stored[=kinds]`: given alone, as `=true` or `=all`, every kind
  (`Stored`); `=false` or `=` none; `=k1,k2` (comma or `+`) those kinds
  (`StoredKinds`); any other name is an error listing the kinds, exit
  status 2. The kinds are core's, go-fast-html's and go-fast-rtf's
  (`generator`, `custom_property`).
- HTML comments in bodies are now stored `markup_comment` (go-fast-html):
  not in default text, shown with `-stored=markup_comment`.
- HTML encapsulated in an Outlook message's RTF body is read as a
  `body.html` child (go-fast-rtf): `poi-message_1979.msg` and
  `poi-message_1980.msg` give their text from the HTML, with no U+FFFD.

### Double-byte character sets

- `internal/charset` decodes Shift_JIS (cp932), GBK/GB2312 (cp936),
  EUC-KR (cp949) and Big5 (cp950) under their WHATWG labels and `cpNNN`,
  in headers, encoded words, text/plain bodies and `.msg`/TNEF 8-bit
  strings. The decoder and the tables (`internal/charset/tables/cp9NN.txt`,
  identical to go-fast-html's) are copied from go-fast-html `be5c679`.
  `tika-testMSG_chinese.msg` (code page 950) now reads `張毓倫` and
  `格式測試` where it gave U+FFFD. GB18030, ISO-2022-JP, EUC-JP and KOI8
  remain undecoded.
- `TestCharsets` uses `euc-jp`, not `shift_jis`, as its undecoded set.

### The command against real mail

- A `.msg` body's code page (`PR_INTERNET_CPID`, `PR_MESSAGE_CODEPAGE`) is
  passed on by its WHATWG label (`windows-1251`, `shift_jis`, `gbk`,
  `euc-kr`, `big5`, `iso-8859-N`, ...), not as `cpNNN`, which
  go-fast-html did not know. go-fast-html pinned at `be5c679`.

- The command was run over the 121 dev files of the public corpus (eml,
  mbox, msg), text and JSON: every document validates, no child fails,
  the whole run takes well under a second.
- `cmd/gofastemail`: an attachment declared `application/octet-stream`,
  or with no type, is read by its name's extension (`.eml`, `.msg`,
  `.htm(l)`, `.xhtml`, `.txt`, `.md`, `.rtf`). An attached `.eml` and a
  `.txt` in Outlook messages were listed, not read.
- `.msg`: with no `PR_MESSAGE_CODEPAGE` and `PR_INTERNET_CPID` UTF-8, an
  8-bit string that is not valid UTF-8 is read in the ANSI code page of
  `PR_MESSAGE_LOCALE_ID` (POI's `ASCII_UTF-8_CP1252_LCID1031.msg` had
  U+FFFD for `öäü`).
- `text.unmapped_glyphs` for a character set that is not decoded is
  given only when bytes were replaced, not for all-ASCII text.
- New `cmd/gofastemail/corpus_test.go` (`TestCommandCorpus`): the
  command's dispatcher over the dev corpus; fails on a panic, a timeout,
  an invalid document or `child.failed`. Skipped without the corpus.

### Children in the command

- go-fast-core pinned at `787b056` (`RenderOptions.Children`).
- `cmd/gofastemail` reads HTML and RTF bodies and attachments: its
  dispatcher hands `text/html` and `application/xhtml+xml` to go-fast-html
  (`fc557a8`, format `html`), `text/markdown` and `text/plain` to it as
  `md` and `txt`, and `application/rtf` and `text/rtf` to go-fast-rtf
  (`b756076`). Attached messages still go to this library; everything
  else is listed. The library package imports neither; the imports test
  allows them in `cmd/` only.
- A text part's MIME `charset` (or a `.msg` body's `PR_INTERNET_CPID`)
  is passed to go-fast-html as `Extractor.Charset`, so an HTML body in
  windows-1251, Shift_JIS and the like is decoded without a `<meta>`.
- New flag `-children` (default true): Markdown and text include each
  embedded document after a line naming it; `-children=false` leaves them
  out. Previously the command printed the top-level document only.

### Command flags

- `cmd/gofastemail` has the shared render flags of the go-fast commands
  (decided 2026-11-20): `-furniture`, `-stored` and
  `-exclude-display[=reasons]` beside `-part-markers`, with the same
  names, values and help text as the other commands. `-part-markers`
  now has the shared help text. Markdown and text only; JSON is
  unchanged.

### Declared, not judged

- go-fast-core pinned at `05bbddb`: schema `0.2`. `Hidden` is now
  `Display` (JSON `display`), with the reasons `hidden` and `no_ink`;
  `hidden_checked` is gone.
- This library reports no display reason: email declares none of its own.
  Headers, the MIME preamble and the epilogue keep their provenance
  (`Metadata.Extra`, notes of type `headers`, `mime_preamble`,
  `mime_epilogue`) whatever their length.
- Removed: the out-of-proportion rule as applied to headers, preamble and
  epilogue, with its lists of machine headers and its token stripping;
  the separate flagged note of a long header; the `text.unshown_outlier`
  and `text.hidden` warnings; the scan of metadata for invisible
  characters; `HiddenChecked`; the command's `-exclude-hidden` flag.
- Characters are kept as they are (zero-width, tag characters,
  bidirectional controls, variation selectors), as before; a test now says
  so for headers, metadata, mailbox notes and bodies.
- Added `BenchmarkExtract` over the public corpus.
