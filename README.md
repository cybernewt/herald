# herald

Publishes [CyberNewt](https://cybernewt.net)'s posts and tells people about them.

When a post is merged into [cybernewt/posts](https://github.com/cybernewt/posts), that repository notifies this one.
Herald then:

1. checks out the posts at that commit and reads them;
2. publishes them to the site, and waits until they are live;
3. announces each new post, once, with every announcing module. There are none yet, only a template to start from.

## Modules

| Kind | Runs | If it fails |
|---|---|---|
| **Publisher** | Every time, with all the posts | The run stops, so nothing announces a post that is not live |
| **Announcer** | Once for each new post | The other modules carry on, and the run is marked as failed |

| Module | Kind | What it does |
|---|---|---|
| [`site`](internal/modules/site/site.go) | Publisher | Tells the site which commit to publish, then waits until the site lists exactly those posts |
| [`template`](internal/modules/template/template.go) | Announcer | Nothing: it is there to copy, and herald never runs it |

### Adding a module

1. Copy `internal/modules/template` to a folder named after your module, and rename the package and the type.
2. Work through each `TODO`: the name, the secret, the start date, the address and the message.
3. Add it to `Announcers` in [`internal/modules/modules.go`](internal/modules/modules.go).
4. If it needs a secret, add it to this repository's Actions secrets, to the `env` of the last step in
   [`herald.yml`](.github/workflows/herald.yml), and to [`.env.example`](.env.example) with the access it needs.
5. Change the tests you copied to match. CI fails if any line has no test.
6. Run the Herald workflow by hand as a dry run, to see what it would announce.

Things to know:

- **`Since` is required.** Posts published before it are never announced, so a new module does not announce the archive.
- **Errors matter.** Wrap an error in `module.NotSent` only if the announcement certainly did not go out. Herald then
  tries again on the next run. After any other error it does not, because a missed announcement is better than two.
  `tools.PostJSON` does this for you.
- **The log is public.** Never log a secret.
- **Titles and summaries come from outside.** Escape them for wherever you send them.

### What was announced

Herald keeps its record in `sent.json` on the `state` branch, which it makes when the first announcement goes out. It
is saved before and after each one.

A post marked `sending` was never finished, and herald warns about it on every run. Look at whether the announcement is
out, then edit `sent.json` on that branch: change `sending` to `sent` if it is, or delete the entry to have it announced
on the next run.

Taking a post off the site does not take back its announcements.

## Setting it up

Make two [fine-grained tokens](https://github.com/settings/personal-access-tokens), each with **Contents: read and
write** on one repository only, and add them as Actions secrets:

| Secret | Add it to | The token can access |
|---|---|---|
| `SITE_DISPATCH_TOKEN` | this repository | `cybernewt/site` |
| `HERALD_DISPATCH_TOKEN` | `cybernewt/posts` | this repository |

[`.env.example`](.env.example) lists the exact settings for each token.

The posts repository starts a run by sending a `posts-updated` event with the commit to publish:

```sh
curl --fail-with-body -X POST https://api.github.com/repos/cybernewt/herald/dispatches \
  -H "Accept: application/vnd.github+json" \
  -H "Authorization: Bearer $TOKEN" \
  -d "{\"event_type\":\"posts-updated\",\"client_payload\":{\"sha\":\"$GITHUB_SHA\"}}"
```

If a run fails, start a new one from the Actions tab with **Only say what would happen** unticked. Do not re-run the old
one: it would publish the posts as they were then.

## Releases

Sending out posts builds nothing: the Herald workflow downloads the latest
[release](https://github.com/cybernewt/herald/releases) and runs it. When code changes on `main` and its tests pass,
[`ci.yml`](.github/workflows/ci.yml) builds it and makes a new release. Changes to only tests, workflows or documents
make none.

If the tests fail on `main`, herald keeps running the release before. To go back to an older version, mark its release
as the latest one, and revert the code on `main` too: the next push there releases whatever differs.

Running the workflow by hand from another branch builds that branch instead, and is always a dry run.

## Development

You need Go 1.24 or later, and git.

```sh
go test ./...                                     # nothing real is contacted
go run ./cmd/herald -posts ../posts -dry-run      # what would happen, for a checkout of the posts repository
```

| Folder | Holds |
|---|---|
| `cmd/herald` | The command |
| `internal/herald` | Runs the modules |
| `internal/module` | What a module is, and the tools it gets |
| `internal/modules` | The list of modules, and the modules themselves |
| `internal/post` | Reads the posts |
| `internal/sent` | The record of announcements |
| `internal/git` | Runs git commands |

## Licence

[GPL-3.0](LICENSE).
