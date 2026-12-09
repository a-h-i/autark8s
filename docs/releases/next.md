## Added

- autark8s admin check:*

## Changed

- update age to version 1.4.0 which now uses post quantum keys by default, legacy keys now cause a deprecation warning. Recommend generating new keys and rotating your secrets if possible

## Notes

- `autark8s update` needs to handle `.gitleaks.toml`: the tools no longer ship one, and a project without it is checked with gitleaks' default rules.
