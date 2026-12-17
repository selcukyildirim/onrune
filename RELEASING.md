# Releasing Onrune

The first public release should be labeled a **source preview**. A working
simulation and a passing local PostgreSQL test are not a production rollout.

## Source preview checklist

- [ ] Select an immutable candidate revision. Agree with the repository owner
  on the public destination and confirm the rights and attribution for all
  included source, examples, and assets. Retain existing license notices.
- [ ] Prefer a new public repository seeded from a reviewed source snapshot.
  Do not change an existing private repository's visibility just to share
  this preview. If preserving history is intentional, review *all* refs that
  would become public, along with issues, pull requests, releases, Actions
  history, logs and artifacts. If exposure is found, rotate the credential;
  hiding it in the current tree is not a remedy.
  See [GitHub's visibility guidance](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/managing-repository-settings/setting-repository-visibility).
- [ ] From a clean extraction of the candidate, run schema validation on both
  example manifests, both CLI demo goals, Go vet and the race suite against a
  disposable PostgreSQL database, and the Vue lockfile install, tests and build.
  If distributing the static docs source, also run its lockfile install and
  build. Review full and runtime-only dependency findings; record unresolved
  findings and scope, not a blanket "secure" claim.
- [ ] Scan the exact source snapshot for secrets and manually review flagged
  items, binary assets and integration fixtures. Verify that the archive
  contains the root license, notices and instructions, no Git metadata,
  local credentials, databases, build artifacts or installed dependencies.
- [ ] Run the demo and signed Docker smoke tests in a real Docker environment.
  If a check is not run, record it as unverified. Do not advertise a
  tested container or ship a container image before this gate passes.
- [ ] Review the changelog and disclose meaningful limitations. Prepare a private
  vulnerability reporting route and verify it from a non-maintainer view
  at launch. Do not ask for reports in public issues.
- [ ] With the owner's approval, publish the reviewed snapshot and release
  notes at the chosen destination. If attaching an archive, include its SHA-256.
  Static site hosting and package registry publication are separate decisions.

Create a source-only archive from tracked files after reviewing the revision:

```sh
revision="$(git rev-parse HEAD)"
git archive --format=tar.gz --prefix=onrune/ \
  -o "onrune-source-${revision}.tar.gz" "$revision"
sha256sum "onrune-source-${revision}.tar.gz"
```

The archive carries no Git history. Keep an internal record of the reviewed
revision and its test outputs. Do not use a whole working-directory ZIP.

## Separate gate: production deployment

Use the [staging acceptance checks](DEVELOPMENT.md#signed-container-release-gate):
prove signed access and live SSE through the target TLS proxy, token rotation,
provider read-back and safe recovery, PostgreSQL restore and operations on the
actual deployment. Do not infer these from a public source release.
