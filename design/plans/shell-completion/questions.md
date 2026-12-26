# Open questions

Both are for the maintainer. Neither holds up iteration 1.

1. **May delivery ship in a patch release?** It raises the minimum mise version, so an adopter with an older mise has to upgrade it before the project loads. That is a breaking change by [our own rule](../../../docs/contributing/changes.md#what-it-says-about-itself), and the last raise shipped in v0.2.0.
   - **Recommended:** a minor release. The other iterations stay patches.
   - **Needed by:** iteration 2.
2. **What comes second, delivery or host names?**
   - **Recommended:** delivery, since each later iteration then reaches every adopter. If it has to wait for a minor release, host names go first.
   - **Needed by:** the end of iteration 1.
