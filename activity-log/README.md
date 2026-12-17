# Live Activity for HolyArrs

A HolyArrs plugin that adds a **Live Activity** page under Plugins. It shows what HolyArrs is doing right now and what it just did, in plain words.

- **Now**: searches for an episode, a season or a show (with the source being checked), releases being sent, downloads with progress, speed and time left, and imports.
- **Recent**: what each search found and picked, grabs, finished and failed downloads, imports, upgrades and things that need your decision. You can filter by Searches, Downloads, Imports or Problems.

Background upkeep, like feed checks, health checks and detail refreshes, stays hidden unless you turn it on.

## See why

Under **Recent**, a line that has a reason shows **Why**. Select it to open the line downwards; select it again to close it.

- **A search that grabbed nothing** (red, *Grabbed nothing*): what happened to every release it found, largest group first, such as "112 were in the wrong language", with the rule's own words and where to change it. **Show them** lists the releases. Below that, the closest miss: the release with the most points that only one rule stopped.
- **A search that grabbed something**: the same breakdown, so you can see what it passed over.
- **A failed search**: which Sources did not answer and why.
- **A failed, stalled or removed download**: the reason, the release, the downloader and the folder.
- **A failed or turned-down import**: each file and why it was not imported.

HolyArrs lists only each episode's or movie's newest search. So Live Activity reads every search as it finishes and keeps a short summary of its reasons in its own data folder: the newest 300 searches, for up to 14 days, with up to 10 example releases per reason. Searches from before Live Activity 1.5.1 can't be recovered. If your pick rules changed after a search, it says so. Opening a line reads `GET /api/v1/titles/{id}/releases` (`library.read`) and changes nothing.

## Resolve a download

Under **Now > Needs you**, hover over a row, tab to its actions button or tap **...** on a touch screen. **Review details** shows the reason, release, available file comparisons and audio requirements. Select an episode or track to review it individually. Search, reject and stop also offer the pending items in a pack when HolyArrs identifies the same set.

The menu offers fixes that fit the decision. Changes require confirmation. Before submitting, the plugin checks that the decision still belongs to the same download and release. A timeout does not retry the action automatically.

When downloads finish out of order, HolyArrs may link a decision to a different release for the same episode or track. Live Activity checks the title and pending slot IDs, shows both downloads and restricts changes to one item. **Reject linked release and search** targets the release named on the confirmation screen. If HolyArrs withholds the selected download's import path, **Match a file in HolyArrs** opens the built-in file picker.

For **Match a file by hand**, optionally grant read access to the completed downloads folder as seen by HolyArrs. The plugin asks HolyArrs to scan the affected folder and copy the file you select. Replacing a library file can permanently delete the previous file depending on HolyArrs settings. No folder grant is needed for the other actions.

## Pin Live Activity

On HolyArrs builds with sidebar pinning, open **Add-ons > Plugins > Live Activity > Can access**. Under **Its pages**, turn on **In the sidebar** and leave **Plugin's choice** selected. Live Activity appears under **Activity**, between **Downloads** and **History**. You can choose a different position in HolyArrs.

The plugin suggests section `activity` and weight `0`. Only the owner can pin the page. Pinning leaves access permissions unchanged. If HolyArrs rejects the suggestion (including version 1.4.0), the plugin registers the same page without it. Use **Open** on the plugin card instead.

## How it works

The plugin declares one page and serves its HTML. The page asks HolyArrs for data through the app's own page bridge (`postMessage`), as this plugin, every few seconds while it is open. It pauses while the tab is hidden.

It reads:

| Route | Permission |
|---|---|
| `GET /api/v1/searches` | `downloads.search.read` |
| `GET /api/v1/jobs/active` | `system.jobs.read` |
| `GET /api/v1/downloads/view` | `downloads.read` |
| `GET /api/v1/needs-decision` | `downloads.decisions.read` |
| `GET /api/v1/titles/{id}` (audio requirements) | `library.read` |
| `GET /api/v1/titles/{id}/releases` (Why on a search) | `library.read` |
| `GET /api/v1/events` (search, download and import kinds only) | `alerts.events.read` |

Plus `pages.add` for the page itself.

Opening the menu does not change anything. These actions use the signed-in user's permissions and the plugin's approved scopes.

| Route | Permission |
|---|---|
| `POST /api/v1/needs-decision/{slot_id}/decide` | `downloads.decisions.change` |
| `POST /api/v1/downloads/{id}/import`, `PUT /api/v1/downloads/{id}/edition` | `downloads.change` |
| `POST /api/v1/manual-import/scan`, `POST /api/v1/manual-import` | `files.import.change` |

## Settings

| Setting | Default | |
|---|---|---|
| Refresh every (seconds) | 5 | 2 to 60. In between, the page estimates progress |
| Show downloads | on | Active downloads and imports under Now |
| Show background work | off | Scheduled upkeep jobs too |
| Recent entries | 40 | 10 to 200 |

## Hosts, folders, data

- **Hosts:** none. The plugin never leaves your server.
- **Folders:** optional read-only access to a completed downloads folder for manual matching.
- **Data:** a summary of why recent searches grabbed what they did, in the plugin's own data folder (`search-reasons.json`). The chosen filter is kept in your own browser.

On upgrade, approve the new scopes in HolyArrs before using the updated plugin.

## Build

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -mod=readonly -o build/amd64/plugin .
```

## Licence

MIT
