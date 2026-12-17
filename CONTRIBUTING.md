# Contributing

Thanks for helping. Obvizard is a [Wails 3](https://v3.wails.io) app: Go for the jobs, GitHub access, snapshots and SQLite, React and TypeScript for the window. It supports macOS ARM64 and Linux AMD64 only.

## Run it

Use Node 24 and the Go version from `go.mod`, then run this from the repository root:

```sh
wails3 dev
```

On Ubuntu 23.10 and later, AppArmor stops WebKit, which draws the window, from starting its sandbox, and Obvizard says so instead of opening. The Debian package brings a profile that allows it; allow your own build once, from the repository root:

```sh
sudo tee /etc/apparmor.d/obvizard-dev > /dev/null <<EOF
abi <abi/4.0>,
include <tunables/global>

profile obvizard-dev $PWD/bin/obvizard flags=(unconfined) {
  userns,
}
EOF
sudo apparmor_parser -r /etc/apparmor.d/obvizard-dev
```

## Before a pull request

```sh
cd frontend && npm run lint && npm run check && npm test && npm run build && cd ..
go mod verify && go vet ./... && go test -race ./...
```

On macOS, add `-tags private_mac_apis` to `go vet` and `go test`.

- Keep changes focused, and test the edge cases.
- Regenerate the bindings after an API change, but never commit `frontend/bindings/`, `frontend/dist/` or `bin/`.
- Check interface changes in both themes, at 800 × 600 and wider.
- [AGENT.md](AGENT.md) has the full conventions, and the frontend ones are in [frontend/AGENT.md](frontend/AGENT.md).

## Security

Report vulnerabilities privately, as explained in [SECURITY.md](SECURITY.md).

## Releases

Releases follow [VERSION.md](VERSION.md).
