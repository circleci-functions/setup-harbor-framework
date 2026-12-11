# Changelog

All notable changes to setup-harbor-framework will be documented in this file. Each release's
section is added by its release PR (see [RELEASE.md](RELEASE.md)) and becomes its GitHub release
notes.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0] - 2026-12-11

The first release. Installs a pinned Harbor and puts `harbor` on `PATH`, with every package
checked against a hash compiled into the function:

* uv 0.13.14, checked against its release checksums
* Harbor locks for 0.26.0 and 0.28.0, plain and with the `e2b` extra; 0.28.0 is the default
* `requirements-file` for any other version or extras
* the environment cached between jobs
* Linux and macOS, on amd64 and arm64
