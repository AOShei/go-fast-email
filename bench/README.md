# Benchmarks against the tools in use today

go-fast-email is measured against the email parsers that data and AI pipelines use:
- from Python, the standard library's `email` package, mail-parser, eml-parser, and Kreuzberg (which has a Rust core);
- from Rust, the `mail-parser` crate.

The tables are in [`comparison.md`](comparison.md). This file says what they show and how to make them again.

## What the comparison shows

The input is 7,551 messages, 56 MB:
- two months of eight Apache mailing lists, as their archives export them;
- the SpamAssassin public corpus (2002 to 2005), which brings HTML bodies, attachments and old character sets.

Every tool measured again on 2026-12-05, go-fast-email at v0.10.3 (go-fast-core v0.4.6). `godoc` now builds v0.11.0, the first release at github.com/go-fast-docs; the figures here are those of v0.10.3.

- **Speed with one worker.** go-fast-email reads every message in 0.51 s.
  - The Rust `mail-parser` crate is faster (0.23 s).
  - Kreuzberg takes 1.8 s (6.2 s and a message of 4.3 s in the run of 2026-11-23; its slowest message now takes 76 ms).
  - The Python parsers are 9 to 30 times slower: mail-parser 4.8 s, `email` 5.8 s, eml-parser 15.1 s.
- **Speed with 24 workers.**
  - go-fast-email takes 0.29 s at Go's default `GOGC`, ahead of Kreuzberg (0.34 s) and Python mail-parser (0.46 s).
  - The Rust crate takes 0.06 s.
  - Messages are small, so the heap stays a few MB and Go's garbage collector runs often. With 24 workers its pauses, not the reading, take most of the time.
  - With `GOGC=200` the batch takes 0.13 s with 94 MB at peak, instead of 37 MB. The table is below and in the library's README.
  - The library keeps Go's default: trading memory for speed is the caller's choice.
- **Memory.** go-fast-email peaks at 23 MB with one worker and 41 MB with 24. Over 24 workers the other tools use 0.7 to 1.6 GB, but for the Rust crate (15 MB).
- **Accuracy.** The test set is the 6,411 messages whose preferred body is plain text that Python's `email` decodes without error.
  - The score is the share of that body's words in a tool's text. Precision says little here, since the tools add headers.
  - go-fast-email, `email` and eml-parser score 1.0000, Python mail-parser 0.9998, the Rust crate 0.9974 and Kreuzberg 0.9892.
  - `email` is where the reference body comes from, so its own score is 1 by construction.
- **Failures.** None for go-fast-email or any other tool except Python's `email`, which raised on 25 messages.

## `GOGC`

| `GOGC` | One worker | Peak | 24 workers | Peak |
|---|---|---|---|---|
| 100 (default) | 0.51 s | 22 MB | 0.30 s | 37 MB |
| 200 | 0.47 s | 31 MB | 0.13 s | 94 MB |
| 400 | 0.43 s | 40 MB | 0.09 s | 219 MB |

## History

- v0.2.1 (2026-11-24): 0.46 s with one worker, 0.28 s with 24.
- v0.10.1 (2026-12-04): 0.53 s and 0.31 s, the same accuracy. Timed on one processor core in turns, with the same harness built against each release: v0.4.3 0.384 s, v0.6.0 0.368 s, v0.7.0 0.367 s, v0.8.0 0.411 s, then 0.414 to 0.417 s to v0.10.1. The step is v0.8.0, which gives every block its bytes in the message (`Loc.Offset`/`Length`, through decoded quoted-printable and base64): about 12% more work, and nothing since.
- v0.10.3 (2026-12-05): 0.51 s and 0.29 s, the same accuracy.

## How it is measured

- Each tool reads every message in one long-lived process, as a pipeline does, first with one worker and then with 24.
  - The time of a message is the call alone, timed after its bytes are read.
  - Wall time, CPU time and peak memory are those of the whole process tree.
- The machine is shared, so `measure.py` waits for it to be quiet before each run.
  - A run is repeated if other processes used it meanwhile.
  - The tables mark a run that stayed disturbed after five attempts.
- Tools that leave an HTML body as HTML have it turned into text by selectolax, the fastest HTML tool in go-fast-html's benchmark.

## Reproducing

The Python tools are pinned in `requirements-text.txt`, the same environment as go-fast-html's benchmark. With `DATA` a directory outside the repository:

```sh
# Messages: eight Apache lists, two months each, and the SpamAssassin corpus.
mkdir -p $DATA/mbox $DATA/sa
for l in airflow-dev camel-users cassandra-user flink-user kafka-users spark-dev tika-dev tomcat-users; do
  for m in 2025-09 2025-10; do
    curl -o $DATA/mbox/$l-$m.mbox "https://lists.apache.org/api/mbox.lua?list=${l#*-}&domain=${l%%-*}.apache.org&d=$m"
  done
done
for f in 20030228_easy_ham 20030228_hard_ham 20030228_spam 20050311_spam_2; do
  curl https://spamassassin.apache.org/old/publiccorpus/$f.tar.bz2 | tar -xj -C $DATA/sa
done
# CORPUS: files to leave out, compared by SHA-256 (an empty directory if none).
python -I bench/make_batch.py $DATA $CORPUS           # pages/*.eml, all.list, manifest.tsv

# Tools.
(cd bench/godoc && go build -o godoc .)
(cd bench/rsdoc && CARGO_TARGET_DIR=../../../bench-env/rust-target cargo build --release)
BENCH_ENV=../bench-env bench/run_all_doc.sh email $DATA/all.list $DATA/results-email \
  go-fast stdlib-email mail-parser eml-parser kreuzberg rs-mail-parser > $DATA/run.log
for g in 100 200 400; do for w in 1 24; do
  GOGC=$g python -I bench/measure.py $DATA/gogc/email/gogc$g-$w/measure.json -- \
    bench/godoc/godoc email $DATA/all.list $DATA/gogc/email/gogc$g-$w $w
done; done

# Accuracy, and the report.
cp $DATA/all.list $DATA/email.list
python -I bench/score_email.py $DATA/email.list $DATA/results-email $DATA/scores-email.json
python -I bench/report_doc.py email $DATA $DATA/gogc > bench/comparison.md
```

`run_doc.py`, `run_all_doc.sh`, `report_doc.py` and `rsdoc` also serve the go-fast-rtf and go-fast-odf benchmarks; `godoc` here runs go-fast-email alone.
