Status: approved 2026-12-21

# Add admins’ SSH public keys to Hetzner Robot (#442, 7c)

Run `autark8s hetzner keys [--apply]` in a project. No hosts are required.
In every case the command leaves the project untouched, makes no host requests
and never uses SSH. Neither output stream reveals credentials, key material
or raw provider replies, even on failure.

## Compare and add

1. Given Robot has Ada’s key under another name and a different key labelled Ben, when I preview without `--apply`, even in a terminal, then I see only Ben’s configured key as missing and Robot’s Ben key as Robot-only, each with name and fingerprint. Nothing is written.
2. Given that difference, when I use `--apply`, then the only write is to add Ben’s configured key under Ben’s name. No key is renamed, replaced or deleted. If Robot refuses the name, the command stops and reports the refusal.
3. Given Robot reports an empty key store, when I apply twice, then the first run adds every distinct configured key and the second reports nothing missing and writes nothing.
4. Given Ada has a valid key and Cy omits `ssh_key`, when I preview or apply, then only Ada’s key is considered. If two admins share a key or a stored key contains a comment, both commands refuse before contacting Robot and identify the problem, just as `admin check --ssh` does.

## Refuse and recover

5. Given no usable admin keys, or a valid key followed by an invalid configured key, when I preview or apply, then the command fails before contacting Robot. It explains what is missing or identifies the admin with the invalid key. Apply the same key type and RSA size rules as `admin add`. A 1024-bit RSA key fails even if Robot already has it. A 2048-bit RSA key passes local validation.
6. Given Robot denies access or returns an unreadable or incomplete key list, when I apply, then the command fails with the reason and makes no additions. An uncertain list never counts as an empty store.
7. Given three missing keys and a confirmed first addition, when Robot rejects the second or its reply cannot confirm the requested fingerprint, then apply exits unsuccessfully. It distinguishes confirmed, failed or uncertain, and unattempted additions. It neither retries nor rolls back.
8. Given Robot stored the second key but its reply was lost, when I run apply again, then it reads Robot afresh and adds only the third key. After a definite rejection it adds both remaining keys once the cause is fixed.

## Script transition

9. Given the installed tools, when I check script help and try `autark8s-robot keys --apply`, then the entry is absent and the invocation fails without writes. The vSwitch commands remain available.
10. Given a rescue request needs a missing admin key, when I run `autark8s-robot host rescue` for that host, then the guidance points to `autark8s hetzner keys --apply`. With the key present the existing rescue flow still works.

## Decisions

- Keep `admin add` accepting public keys with trailing comments and stripping those comments before storing them. Reuse the existing project SSH validation rules.
- Treat a reused label as independent of identity. Let Robot reject an addition if necessary. Never invent a replacement label.
- Require confirmation of the submitted fingerprint before proceeding. An ambiguous success may require another operator run.

## Acceptance and limits

Review the write and recovery cases (2–8) individually. Show
the CLI output, exit status, local Robot request history and unchanged fixture
project, with SSH blocked and fixture credentials only. Exercise the script
transition against the same fake provider. Rescue migration is a later slice.

Offline fixtures cannot establish Robot’s actual empty-store response, label
restrictions, add confirmation or how soon a new key appears. A separately
authorized disposable account could show preview, addition and repeat against
Robot. No live operation is part of this draft.
