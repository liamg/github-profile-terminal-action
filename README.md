# github-profile-terminal-action

This is the code that generates my [profile README.md](https://github.com/liamg).

<img alt="Example activity graphic" src="https://raw.githubusercontent.com/liamg/liamg/master/assets/activity-dark.svg" width="100%">

It generates:

- an activity graphic: contributions and stars received per day over the last 30 days, alongside your latest public commit and newest follower
- a card for each of your latest blog posts, from an RSS/Atom feed

Everything is an SVG in light and dark versions, chosen to match the viewer's GitHub theme. Each post card is its own link. Your pinned repositories already appear on your profile below the README, so there are no repository cards.

## Usage

Add a workflow to your profile repository (the one named after your username). This one updates every 4 hours:

```yaml
name: auto-update

on:
  workflow_dispatch:
  schedule:
    - cron: 0 */4 * * *

permissions:
  contents: write

jobs:
  build:
    name: auto update
    runs-on: ubuntu-latest

    steps:
    - uses: actions/checkout@v4
    - uses: liamg/github-profile-terminal-action@v2
      with:
        token: ${{ secrets.GITHUB_TOKEN }}
        feed_url: https://www.liam-galvin.co.uk/feed.xml
        twitter_username: liam_galvin
```

### Token

The default `GITHUB_TOKEN` is enough. It can't read the stargazers of your other repositories, though, so stars per day are worked out from your total star count, recorded in `assets/state.json` on each run: the stars graph starts empty and fills in from the first run.

To show the last 30 days of stars straight away, pass a [fine-grained personal access token](https://github.com/settings/personal-access-tokens/new) with **Repository access: Public repositories (read-only)** and no other permissions instead. The generated files are always pushed using the workflow's own `GITHUB_TOKEN`.

### Inputs

| Input | Description |
|---|---|
| `token` | `secrets.GITHUB_TOKEN`, or a read-only token for full star history (see above). |
| `feed_url` | RSS/Atom feed for latest posts. |
| `twitter_username` | X/Twitter username to link to. |

### Notes

- Contributions come from your contribution calendar, so private contributions are included only if you show them on your profile.
- GitHub doesn't record when someone followed you, so the newest follower's date is when the action first saw them.
- The latest commit only ever comes from a public repository.

The embedded font is [Share Tech Mono](https://fonts.google.com/specimen/Share+Tech+Mono), licensed under the SIL Open Font License (see `profile/fonts/OFL.txt`).
