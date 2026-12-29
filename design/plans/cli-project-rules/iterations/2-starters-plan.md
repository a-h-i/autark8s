# Starters write valid files: the builder's plan

Builds [the scenarios](2-starters-scenarios.md). Removed before the merge.

1. **Text as text** (scenario 1, E1 to E5): one `yamlText` for every starter.
2. **Schema before writing** (scenario 2, E6, E9, E12): each topology file is checked once rendered.
3. **Settings and derived files before secrets** (scenarios 2, 3, 6, 7, E7, E8): the settings become a function from text to text. The derived files are planned on a scratch copy of the project that holds the proposed files, and written to the real one.
4. **Names** (scenarios 4, 5, E10, E11, E13).
5. **Release note, design pages, and this plan removed.**

What could bite:

- A plan made in the scratch copy writes there, or names it in an error.
- `.git` and `.terraform` in the copy: large, and no plan reads them.
- The undo restores settings the command never wrote.
