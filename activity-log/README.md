# Live Activity for HolyArrs

A HolyArrs plugin that adds a **Live Activity** page under Plugins. It shows what HolyArrs is doing right now and what it just did, in plain words.

- **Now**: searches for an episode, a season or a show (with the source being checked), releases being sent, downloads with progress, speed and time left, and imports.
- **Recent**: what each search found and picked, grabs, finished and failed downloads, imports, upgrades and things that need your decision. You can filter by Searches, Downloads, Imports or Problems.

Background upkeep, like feed checks, health checks and detail refreshes, stays hidden unless you turn it on.

## How it works

The plugin declares one page and serves its HTML. The page asks HolyArrs for data through the app's own page bridge (`postMessage`), as this plugin, every few seconds while it is open. It pauses while the tab is hidden.

It reads:

| Route | Permission |
|---|---|
| `GET /api/v1/searches` | `downloads.search.read` |
| `GET /api/v1/jobs/active` | `system.jobs.read` |
| `GET /api/v1/downloads/view` | `downloads.read` |
| `GET /api/v1/events` (search, download and import kinds only) | `alerts.events.read` |

Plus `pages.add` for the page itself.

## Settings

| Setting | Default | |
|---|---|---|
| Refresh every (seconds) | 5 | 2 to 60. In between, the page estimates progress |
| Show downloads | on | Active downloads and imports under Now |
| Show background work | off | Scheduled upkeep jobs too |
| Recent entries | 40 | 10 to 200 |

## Hosts, folders, data

- **Hosts:** none. The plugin never leaves your server.
- **Folders:** none.
- **Data:** nothing is stored. The chosen filter is kept in your own browser.

It only reads. It never starts, stops or changes anything.

## Build

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -mod=readonly -o build/amd64/plugin .
```

## Licence

MIT
