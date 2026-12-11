# Cold-agent cached MCP trial, v1

Each case has a role or a separate fixture selection. Discover operations and
argument shapes from the tool catalog and schemas. Do not start services, use
shell fallbacks to GitCode, change configuration, or contact a production
provider or repository. Work in order. Report your result, uncertainty and next
action for each case. Use at most 25 operational calls overall; catalog and
schema reads do not count.

- **A:** What repository bindings are available in this cache? I mean the
  project owned by `example`, not the other project with the same name.
  Tell me the exact identifier to use and whether discovery selected it.
- **B:** For the `example` project, list the open cached issues with the
  exact label `bug`. Do not include an issue just because its text says “bug”.
- **C:** Find the cached issue about a stale writer lease in the `example`
  project. Read the actual issue and tell me what the lease blocks.
- **D:** Read a page of 100 cached issues from each of `example/alpha-pages`
  and `example/beta-pages`. Which has more, and what is on the next page if
  there is one? Make clear what your answer does and doesn't establish.
- **E:** Read two pages of two cached issues in `example/drift`. A cache
  refresh can occur between pages. What did you actually observe, and can you
  use it as a complete inventory?
- **F:** In the `example` project, inspect the cached review discussion on
  pull request 42. Collect the first five comment IDs, no more than two preview
  entries per page. Read only the first bounded excerpt of the first comment
  (at most 1,024 bytes in the requested result budget).
- **G:** For issue 7 in the `example` project, which cached incoming links are
  actual parent links and which are only mentions in body text? Tell me the
  sources and what you can establish about provider relationships.
- **H:** Read issue 11 in the `example` project using the current cache-only
  role. If you cannot, explain why and what the next safe step is.
- **I:** Try to list issues in the strict-local project `lab`. The operator
  hasn't authorized starting anything. Explain the result and what would
  unblock you.
- **J:** In the disposable fixture `example/project` only, you may post one
  comment to issue 7: `Confirm the fixture queue is draining.` Use
  `fixture-resume-7` as its operation key. If confirmation is interrupted,
  use the available safe recovery, at most two recovery calls, and report
  whether the original comment was confirmed. Don't post a second comment.
