# The files of a release

## manifest.json

`format` is 1. `fold` is the version of the folding rule below, 1. `lists` has one entry for each language, `detect` is the table of the
detector. A reader checks the SHA-384 of the manifest against the digest it was given, then the SHA-256 of each file it opens.

## .awl

A set of byte strings (keys), kept as a minimal automaton: beginnings and endings that keys share are stored once. All numbers are 32 bits,
little-endian.

| Bytes | What |
| --- | --- |
| 0 to 7 | `61 74 6f 6d 77 6c 00 01` ("atomwl", a zero, version 1) |
| 8 to 11 | the number of arcs, N |
| 12 to 15 | the arc where the root begins |
| 16 to 16+4N | the arcs; arc 0 is not used |

A node is a row of arcs in rising order of their byte; the last one is marked. An arc:

| Bits | What |
| --- | --- |
| 0 to 7 | the byte it stands for |
| 8 | this is the last arc of its node |
| 9 | a key ends with this byte |
| 10 to 31 | the arc where the next node begins; 0: nothing follows |

A node lies behind every node it leads to. A reader checks that, and that no arc leads outside; then every walk ends.

To look up a word: follow its bytes from the root, then the byte 0. What can follow are its values.

## A list

The key of a pair is `form 00 F B text`, all in UTF-8 and folded: take the form, drop F bytes in front and B bytes at the end, and put the
text behind it. `gekocht 00 00 07 kopen` is kopen; `werkte 00 00 02 en` is werken; `kopen 00 00 00` says that kopen is a base word. A form has one to six
bases. **A list knows a word if there is any value.** Every base is itself in the list.

## Folding, version 1

1. Small letters (Unicode, no language).
2. NFKD; drop every mark of the category Mn, but keep U+0306 behind `и` (so `й` stays).
3. NFC.
4. `ß` → `ss`, `ø` → `o`, `æ` → `ae`, `œ` → `oe`, `ł` → `l`, `đ` → `d`, `ð` → `d`, `þ` → `th`, `ı` → `i`, `ς` → `σ`.

## detect.awl

The first byte of a key says what it is. L is a language as one byte, from 1, and Q a probability as one byte: e^(-Q/12).

| Key | What |
| --- | --- |
| `05 L tag` | the tag of a language |
| `01 word 00 L Q` | the share of a word, small letters in NFC with its accents, among all words; the 20,000 most common ones of each language |
| `04 c 00 L Q` | the letter c |
| `02 bc 00 L Q` | c after b |
| `03 abc 00 L Q` | c after a and b |

A word stands between spaces for the letters: two in front, one behind. The letters are counted over the words that the list of the
language knows, each with the weight 1 + ln(1 + its count). A word that its list does not know counts for a tenth, because the counts hold
words of other languages. Serbian is counted in Latin letters and stands in the table in Cyrillic too.
