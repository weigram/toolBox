# scripts

## sign-selfsigned.sh

Builds toolBox and signs it — and the window-capture helper — with a **stable
self-signed identity**, so macOS's screen-recording (and accessibility) grant
survives a rebuild.

```sh
scripts/sign-selfsigned.sh            # create the identity once, build, sign
scripts/sign-selfsigned.sh sign-only  # re-sign an existing build + helper
```

Why: an **ad-hoc** signature pins the app to its cdhash, which changes every
build, so macOS sees a new app and forgets the Screen Recording permission each
time. Signing with a real (self-signed) certificate in the local keychain gives
a **certificate-based designated requirement** that does not change on rebuild,
so the grant sticks.

It creates the identity `toolBox Self-Signed` in
`~/Library/Keychains/toolbox-signing.keychain-db` (password `toolbox`) the first
time, and writes `macos.signingIdentity` into `mygo.json`, so plain
`go tool mygo build` also signs the app with it afterwards. Run `sign-only`
after a plain build to also re-sign the capture helper.
