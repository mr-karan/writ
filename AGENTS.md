# Writ

Writ is a control plane that runs OpenTofu for many applications and teams. `go list -f '{{.ImportPath}}: {{.Doc}}' ./...` prints the package map, and `docs/contributing/architecture.md` says why the code is shaped this way.

- Run `just check` before every commit, and the gates `CONTRIBUTING.md` lists for what you changed. A check that fails says which rule it holds.
- Work only in your own worktree or a clone of your own. Never change the checkout at the repository root, and never run `git config` on the shared repository.
- `just check` runs every test where no network exists but loopback, so a test that reaches a real host fails. While you work, run the tests you changed the same way: `just go-test ./internal/oidc -run '^TestVerifyChecks$'`. It takes any `go test` flags and keeps the result of a package that did not change, so leave out `-count=1`. Run any other code that can call a cloud API, such as a scratch probe, through `internal/archtest/loopback.sh`.
- Authentication protocols use established libraries, never code written from the spec: WebAuthn through `github.com/go-webauthn/webauthn`, TOTP through `github.com/pquerna/otp`. Compare secrets with `crypto/subtle`.
- User-facing text follows `docs/contributing/style.md` and the terms of `docs/concepts/glossary.md`, and shows only output that a real run printed.
