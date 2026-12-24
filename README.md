# Word lists

For each of 23 European languages, a small file that knows the base word of a form: `children` gives `child`, Dutch `gekocht` gives
`kopen`, Russian `шёл` gives `идти`. And one file, `detect.awl`, from which a program tells in which of these languages a text is.

A release is a directory: `manifest.json`, one `<language>.awl` for each language, `detect.awl` and `LICENSES/`. **The SHA-384 of
`manifest.json` names the release**, and the manifest holds the SHA-256 of every other file. [FORMAT.md](FORMAT.md) describes the files.

## Licence

There is no single one. `manifest.json` names the licence of each file, and its sources with version, address, licence and attribution.

| What | Licence |
| --- | --- |
| every list but Norwegian, and `detect.awl` | [CC BY-SA 4.0](LICENSES/CC-BY-SA-4.0.txt): name the sources, and pass on a changed list under the same licence |
| `nb.awl` (Norwegian Bokmål) | [CC BY 4.0](LICENSES/CC-BY-4.0.txt): name the source |
| our own pairs, `own/` | [CC0 1.0](LICENSES/CC0-1.0.txt) |
| the programs in this repository | [MIT](LICENSES/MIT.txt) |

- **Wiktionary** (20 of the 23 languages) is under CC BY-SA 4.0 and the GFDL at once; we take it under CC BY-SA 4.0
  ([Wiktionary:Copyrights](https://en.wiktionary.org/wiki/Wiktionary:Copyrights)).
- **OpenCorpora** (Russian, together with Wiktionary) is under CC BY-SA 3.0. Section 4(b) of that licence allows a changed work under a
  later version, and `ru.awl` is one, so it is under 4.0. Its text is in [LICENSES](LICENSES/CC-BY-SA-3.0.txt).
- **Sloleks** (Slovenian) is under CC BY-SA 4.0, **Norsk Ordbank** (Norwegian) under CC BY 4.0, **FrequencyWords** (the counts of words
  behind `detect.awl`) under CC BY-SA 4.0.

What a program does with a list is not covered by the list's licence in our reading, but an index that keeps many base words may be: ask
a lawyer before you pass such an index on. This is no legal advice.

## Build

```
go build -o wordlists .
./wordlists fetch      # the sources, 1.9 GB, each checked against the SHA-256 in sources.json, into cache/
./wordlists extract    # what we need of them, 130 MB, checked the same way, into pairs/
./wordlists build      # the release, into dist/; prints the digest, and checks it against RELEASE
./wordlists verify     # checks a release: every digest, and that every list reads
./wordlists dump nl    # a list as text: form, tab, base
```

The same pairs give the same bytes. `build` needs about 4 GB of memory and three minutes, most of it for Finnish.

**The sources from kaikki.org have no lasting address.** Their owner replaces the files when Wiktionary is read again, and then `fetch`
stops with another SHA-256. So `pairs/` belongs to each release as a second download: with it, `build` gives the same release years later.
To move to new sources: empty their `sha256` and `pairs_sha256` in `sources.json`, run `fetch` and `extract` with `-pin` in front (`./wordlists -pin fetch`), then
`./wordlists -accept build`, and compare the counts in the manifest with the last release.

## What is taken, and what is dropped

- Only pairs of plain words: letters and accents, of the alphabet of the language, at most 40.
- Folded: small letters without accents (`FORMAT.md` has the rule). `ё` becomes `е`; `й` stays.
- Not forms, so left out: headings of tables, transcriptions into another alphabet, abbreviations, misspellings, archaic and obsolete
  forms, the neighbours in a table of pronouns (`me` in the table of `I`). A spelling such as `colour` for `color` stays if both have five letters
  or more and nothing but a country is said about it.
- A word with more than six bases keeps only itself, if it is one of them, and otherwise has none: it is a pronoun, or a table that was read
  wrongly. A base is always known as a word of its own.
- A base that is itself only a form gives way to its own base: `gekochte`, `gekocht`, `kopen`.
- Dutch diminutives are forms (`huisje` of `huis`). In other languages they are words of their own.

## A language in, a language out

A language is in if its list knows at least 80 % of the 5,000 most common words (`common` in the manifest). Looked at and left out in
December 2026: Estonian, Latvian, Lithuanian, Slovak, Icelandic, Norwegian Nynorsk (below 80 %), Irish, Maltese and Faroese (no
count of common words to test with), Ukrainian and Belarusian (the count of common words was not clean, so they are not judged).

Bosnian, Croatian and Serbian come from one source, which does not tell them apart: `bs.awl` and `hr.awl` are the same bytes.

## A missing word

Add the pair to `own/<language>.tsv`. A line that begins with `-` takes a wrong pair out.
