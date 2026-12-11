# setup-harbor-framework

Installs [Harbor](https://harborframework.com), the framework for evaluating agents and models in
sandboxed environments, and puts `harbor` on `PATH` for the rest of the job. (This is not the
Harbor container registry.)

Every package Harbor runs on, not only Harbor, is [checked against a hash compiled into
setup-harbor-framework](#how-harbor-is-verified), and the environment is cached between jobs.

```yaml
version: 2.1

functions:
  setup-harbor-framework: github.com/circleci-functions/setup-harbor-framework@v0.1.0

jobs:
  # Run a task with Harbor's Docker environment, on a machine executor.
  eval:
    machine:
      image: ubuntu-2404:current
    steps:
      - checkout
      - setup-harbor-framework
      - run: harbor run -p tasks/my-task -a oracle

  # Pin Harbor, and add a sandbox backend.
  eval-e2b:
    docker:
      - image: cimg/base:stable
    steps:
      - checkout
      - setup-harbor-framework:
          with:
            version: "0.26.0"
            extras: e2b
      - run: harbor run -p tasks/my-task -a claude-code --env e2b
```

`circleci function add setup-harbor-framework` writes the `functions:` entry for you, pinned to
the latest release. Each [flag](#flags) is a `with:` key.

Harbor reads its own credentials, such as `ANTHROPIC_API_KEY` for the agent or `E2B_API_KEY`
for the e2b backend, from the job's environment. setup-harbor-framework needs none.

## Flags

| Flag | Default | What it does |
|------|---------|--------------|
| `version` | the newest Harbor this release has a lock for (0.28.0 in v0.1.0) | Exact Harbor version, such as `"0.26.0"`. Versions without a lock need `requirements-file`. |
| `extras` | none | Comma-separated Harbor extras, such as the `e2b`, `modal` or `daytona` sandbox backends. Must be a combination this release has a lock for, unless `requirements-file` is set. |
| `requirements-file` | none | A hashed requirements file to install instead of a shipped lock. See [Other versions](#other-versions-and-extras). |
| `python` | `"3.12"` | Python for Harbor's environment. Harbor needs 3.12 or newer. |
| `cache` | `true` | Restore the environment from the job cache, or save it there right after installing. |

Quote version numbers, so YAML keeps them as strings.

## How Harbor is verified

setup-harbor-framework installs [uv](https://docs.astral.sh/uv/) at a pinned release, checked
against a SHA-256 compiled into the function. uv then makes a fresh Python environment and
installs Harbor from a lock that also ships inside the function: one per Harbor version and set
of extras, listing every package with its hashes. uv installs with `--require-hashes`, so a
package that differs from the lock, or isn't in it, fails the step.

v0.1.0 has locks for:

| Harbor | Extras |
|--------|--------|
| 0.26.0 | none, `e2b` |
| 0.28.0 | none, `e2b` |

Versions are exact. `latest` and ranges are refused, so what gets installed is decided when you
pin setup-harbor-framework, not when the job runs.

uv downloads the Python too, so the image's own Python, if it has one, never decides which
Python Harbor runs on.

## Other versions and extras

For a Harbor version or set of extras this release doesn't have a lock for, compile your own and
commit it:

```sh
echo 'harbor[modal]==0.29.0' > harbor.in
uv pip compile harbor.in --universal --generate-hashes --python-version 3.12 -o .circleci/harbor.txt
```

```yaml
- setup-harbor-framework:
    with:
      version: "0.29.0"
      requirements-file: .circleci/harbor.txt
```

The file must pin `harbor==<version>`, and `version`, when set, must match it. Put extras in the
file, as above, rather than in `extras`.

## Caching

The environment and the Python it runs on are saved to the job cache right after they are
installed, and restored in later jobs, where nothing is downloaded. The cache key covers the
lock's contents, the Python version, the platform and where the environment lives, since a
Python environment only works at the path it was made in.

The environment is saved before later steps run, so packages they install into it are not
cached. Set `cache: false` to install afresh every time.

## Platforms

Linux and macOS, on amd64 and arm64. Windows is not supported: the step fails straight away.

Harbor's `docker` environment needs a Docker daemon: use a machine executor, or
`setup_remote_docker`. Its cloud backends, such as e2b, run anywhere.
