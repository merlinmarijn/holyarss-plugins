# Why not downloaded? for HolyArrs

A HolyArrs plugin that explains why a search found releases but grabbed none.

HolyArrs judges every release a search finds and stores the verdict: each rule it checked, which one failed and the points it scored. This plugin reads those verdicts and groups the releases by the rule that stopped them, so "200 found, nothing grabbed" becomes "112 wrong language, 41 too small, 30 not enough points, 17 turned down before".

## On the title page

Open a movie, show or artist in your Library. When something is still missing, a **Why not downloaded?** section says what happened in a few sentences:

> HolyArrs found 200 releases, but none passed your pick rules.
> 3 hours ago · still missing: S01E05
>
> **112** were in the wrong language: German audio; wants English · change in Settings > Pick rules
> **41** were too big or too small
> **30** scored too few points
> **+17** for other reasons
>
> The closest one failed only because it was in the wrong language.

It also says when no downloader takes the protocol, when HolyArrs does not search for the title yet, when your pick rules changed after the search, and when the last search found nothing or failed.

The section leaves out release and Source names by default, because everyone who can open the title sees it. Turn on **Show release and Source names on title pages** to add them.

## The Why not downloaded? page

**See every search and why** opens the plugin page: a live timeline of HolyArrs' searches, newest first, in the same style as Live Activity. It refreshes every 15 seconds while open.

- Each search is one line in its colour: **Grabbed nothing**, **Grabbed**, **Waiting**, **Search failed** or **Searching**, with a sentence such as "Found 200 releases. None passed your pick rules."
- **Grabbed nothing** shows only the searches that need explaining; **All searches** shows every one. Filter by title name.
- Select **Why** on a search to open it. It says what happened to the releases ("112 were in the wrong language"), where to change each rule, the closest miss, and what you can do. **Show them** lists the releases behind a reason.
- Coming from a title page, the page opens that title's newest search.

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
| `GET /api/v1/searches` | `downloads.search.read` | The timeline of searches |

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
