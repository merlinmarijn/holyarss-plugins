# Why not downloaded? for HolyArrs

A HolyArrs plugin that explains why a search found releases but grabbed none.

HolyArrs judges every release a search finds and stores the verdict: each rule it checked, which one failed and the points it scored. This plugin reads those verdicts and groups the releases by the rule that stopped them, so "200 found, nothing grabbed" becomes "112 wrong language, 41 too small, 30 not enough points, 17 turned down before".

## On the title page

Open a movie, show or artist in your Library. When something is still missing, a **Why not downloaded?** section shows:

- How many releases the newest searches found, and how many passed your pick rules.
- Which episodes are still waiting (shows).
- One row per reason, largest first, with the rule's own words and where to change it.
- The closest miss: the release with the most points that failed only one rule.
- Notes when no downloader takes the protocol, the title is not searched yet (release gate), the pick rules changed since the search, or the last search found nothing or failed.

The section leaves out release and Source names by default, because everyone who can open the title sees it. Turn on **Show release and Source names on title pages** to add them.

## The breakdown page

**Open the full breakdown** opens the plugin page. It opens the title you looked at last; you can also find any Library title, or pick one from **Recent searches that picked nothing**.

- Pick **Episodes still missing**, **Every release** or a single episode.
- Open a reason to see each release in it with its Source, size, seeders, points and every rule HolyArrs checked.
- **Closest misses** lists the five releases that failed only one rule.

The page reads through HolyArrs with your own rights. It needs the right to manage the Library.

## Limits

- HolyArrs keeps only each episode's newest search. An older search's reasons are gone once a new one runs.
- Search results that were not picked, held, turned down or sent are cleaned up after 14 days.
- After you change pick rules, the stored reasons are the old rules' reasons. The plugin says so; search again.
- Up to 2,000 releases are read per title.

## How it works

| Route | Permission | Used for |
|---|---|---|
| `GET /api/v1/titles/{id}` | `library.read` | Title, release gate, Slot states |
| `GET /api/v1/titles/{id}/episodes` | `library.read` | Which episodes still need a copy |
| `GET /api/v1/titles/{id}/releases` | `library.read` | Releases of the newest searches with their verdicts |
| `GET /api/v1/library/search` | `library.read` | Finding a title on the page |
| `GET /api/v1/searches` | `downloads.search.read` | Recent searches that picked nothing |

Plus `pages.add` for the page and `pages.title-section` for the title section. The plugin changes nothing.

HolyArrs waits 2 seconds for a title section. The plugin answers from a 45-second cache, and when a read takes longer it shows the last card and finishes in the background.

## Settings

| Setting | Default | |
|---|---|---|
| Show the section | Only when something is missing | Or on every searched title |
| Count better copies too | off | Also explain searches for a better copy |
| Show release and Source names on title pages | off | Names stay on the breakdown page otherwise |

## Hosts, folders, data

- **Hosts:** none. The plugin never leaves your server.
- **Folders:** none.
- **Data:** nothing is stored on disk. Cards and the list of recently opened titles live in memory.

## Build

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -mod=readonly -o build/amd64/plugin .
```

## Licence

MIT
