> There are two hard problems in computer science: cache invalidation, naming things and off-by-one errors. <!--markdownlint-disable MD041 -->
>
> -- [Leon Bambrick](https://twitter.com/secretGeek/status/7269997868)

# Clyde

_Right Turn Clyde!_

______________________________________________________________________

Another experiment. My very naive attempt at detecting "hijacked" or "squatted" Go modules. Still a work in progress. For each module, it looks the repository up on GitHub, shows the facts (when it was created, last push, stars, whether it's archived, whether it's a fork and of what) and flags anything worth a second look. It doesn't score modules or decide what's safe. That part's up to you. There is likely more nuance to suss out. Maybe number of commits after it was forked. Maybe traversing the fork(s) to identify patterns? Probably rub some AI on it.

I may take this a little further. I may never revisit this. But it's an itch I needed to scratch. Only time will tell.

## Usage

```sh
# Check one or more repos
go run main.go esacteksab/httpcache
go run main.go google/go-github github.com/docker/docker

# No repos: check every module in ./go.mod
go run main.go

# JSON, for piping into other tools
go run main.go --json
```

Repos can be `owner/repo`, `github.com/owner/repo` or `https://github.com/owner/repo`. `--json` can go before or after them.

Set `GITHUB_TOKEN` to get GitHub's authenticated rate limit (5,000 requests an hour instead of 60). Responses are cached in a `clyde` folder in your user cache directory (`~/.cache/clyde` on Linux, `~/Library/Caches/clyde` on macOS). Without a token, every lookup still counts against the 60, even when the response comes from the cache. GitHub only skips counting unchanged (`304 Not Modified`) responses for requests that carry a token.

Token, cache and rate-limit messages go to stderr, so results on stdout stay clean. Add `2>/dev/null` to hide them.

## Warnings

| Code        | Means                                                                        |
| ----------- | ---------------------------------------------------------------------------- |
| `fork`      | The repo is a fork. Clyde names the repo it was forked from.                 |
| `new`       | The repo was created less than 30 days ago.                                  |
| `archived`  | The repo is archived.                                                        |
| `moved`     | The module path redirects to a different `owner/repo` on GitHub.             |
| `not_found` | GitHub returned 404. The repo was deleted, is private, or the path is wrong. |

A warning means "take a look," not "this is malicious." `github.com/docker/docker` gets `moved` because Docker renamed the repo to `moby/moby`. Modules not hosted on GitHub are skipped.

### A little more scratching

A Happy Module

```text
github.com/google/go-github
  Repo:       google/go-github
  Created:    2013-05-24 (4950 days ago)
  Last push:  2026-12-11
  Stars:      11360
  Archived:   no
  Fork:       no
   No warnings

B===================================================D
```

A Forked Module

```text
github.com/esacteksab/httpcache
  Repo:       esacteksab/httpcache
  Created:    2025-04-02 (620 days ago)
  Last push:  2026-11-14
  Stars:      0
  Archived:   no
  Fork:       yes, of bored-engineer/httpcache (originally gregjones/httpcache)
   fork of bored-engineer/httpcache

B===================================================D
```

An Archived Module

```text
github.com/google/btree
  Repo:       google/btree
  Created:    2014-07-31 (4517 days ago)
  Last push:  2024-08-21
  Stars:      4160
  Archived:   yes
  Fork:       no
   repository is archived

B===================================================D
```

A Moved Module

```text
github.com/docker/docker
  Repo:       moby/moby
  Created:    2013-01-18 (5076 days ago)
  Last push:  2026-12-12
  Stars:      72380
  Archived:   no
  Fork:       no
   module path points to docker/docker, but GitHub redirects to moby/moby

B===================================================D
```

A Module Not Hosted on GitHub

```text
golang.org/x/mod
   Skipped: not hosted on GitHub

B===================================================D
```

The Same Moved Module, as JSON

```json
[
  {
    "module": "github.com/docker/docker",
    "checked": true,
    "facts": {
      "repo": "moby/moby",
      "url": "https://github.com/moby/moby",
      "created_at": "2013-01-18T18:10:57Z",
      "age_days": 5076,
      "pushed_at": "2026-12-12T18:18:03Z",
      "stars": 72380,
      "archived": false,
      "fork": false
    },
    "warnings": [
      {
        "code": "moved",
        "message": "module path points to docker/docker, but GitHub redirects to moby/moby"
      }
    ]
  }
]
```

List only the modules with warnings:

```sh
go run main.go --json 2>/dev/null | jq -r '.[] | select(.warnings | length > 0) | "\(.module): \(.warnings | map(.code) | join(", "))"'
```

```text
github.com/docker/docker: moved
```

See the [CHANGELOG](./CHANGELOG.md) for additional details.

## References

For greater insight or understanding, I stumbled upon these two blog posts:

- [https://mhouge.dk/blog/rogue-one-a-malware-story/](https://mhouge.dk/blog/rogue-one-a-malware-story/)
- [https://alexandear.github.io/posts/2025-02-28-malicious-go-programs/](https://alexandear.github.io/posts/2025-02-28-malicious-go-programs/)

I originally heard about this on Reddit in [r/golang](https://www.reddit.com/r/golang/comments/1jbzuot/someone_copied_our_github_project_made_it_look/)

Be careful out there!

### Attribution

A shout-out to my buddy Claude! They were often wrong the first few times, but we persevered and came through the other side. Some Go packages have non-existent documentation like I'm supposed to know this shit or something. Damn, help a n00b out, throw us a bone with a quick how-to, even if it is littered with shitty poorly named variables that just confuse the reader further and don't reflect a real-world use case. _Anything_ is better than nothing. Claude's largest contribution was providing an example of using `httpcache` with `go-github`.
