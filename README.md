# github-profile-terminal-action

This is the code that generates my [profile README.md](https://github.com/liamg).

<img alt="Example activity graphic" src="https://raw.githubusercontent.com/liamg/liamg/master/assets/activity-dark.svg" width="100%">

It generates:

- an activity graphic: contributions, stars received and new followers per day over the last 30 days, alongside your latest public commit, latest stargazer and newest follower
- a card for each of your most starred repositories
- a card for each of your latest blog posts, from an RSS/Atom feed

Everything is an SVG in light and dark versions, chosen to match the viewer's GitHub theme. Each card is its own link.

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
        token: ${{ secrets.PROFILE_TOKEN }}
        feed_url: https://www.liam-galvin.co.uk/feed.xml
        twitter_username: liam_galvin
```

### Token

The default `GITHUB_TOKEN` can only see the profile repository itself, so it can't read your other repositories' stars. Create a [fine-grained personal access token](https://github.com/settings/personal-access-tokens/new) with **Repository access: Public repositories (read-only)** and no other permissions, then save it as a secret named `PROFILE_TOKEN` in your profile repository. The generated files are still pushed using the workflow's own `GITHUB_TOKEN`.

### Inputs

| Input | Description |
|---|---|
| `token` | A fine-grained personal access token with read-only access to public repositories (see above). |
| `feed_url` | RSS/Atom feed for latest posts. |
| `twitter_username` | X/Twitter username to link to. |
| `extra_repo` | An extra repository to show that isn't owned by you, e.g. `org/repo`. |
| `extra_repo_description` | Description to use for the extra repository. |

### Notes

- Contributions come from your contribution calendar, so private contributions are included only if you show them on your profile.
- GitHub doesn't record when someone followed you, so the action saves your follower count to `assets/state.json` on each run. The followers graph fills in over the first few days.
- The latest commit only ever comes from a public repository.

The embedded font is [Share Tech Mono](https://fonts.google.com/specimen/Share+Tech+Mono), licensed under the SIL Open Font License (see `profile/fonts/OFL.txt`).
