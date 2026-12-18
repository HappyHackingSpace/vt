## How to Contribute
We welcome contributions from everyone! Here's how you can contribute:

### Develop something

1. **Fork the Repository**
    Start by forking our [vt repository](https://github.com/HappyHackingSpace/vt).

2. **Create a New Branch**
    - Always base your work from the `main` branch.
    - Make your changes
    - If you want to add a new vulnerable target template, please contribute to our separate templates repository: [vt-templates](https://github.com/HappyHackingSpace/vt-templates). You can check the [example template](https://github.com/HappyHackingSpace/vt-templates/blob/main/cves/vt-2024-53995/index.yaml).
    - Test your changes locally before submitting
    - If you change a rule for template files, read [docs/template-schema.md](docs/template-schema.md): it lists each rule and the test that proves it.

3. **Submit a Pull Request**
    - Open a pull request targeting the **`main`** branch
    - CI will automatically run linting, security scans, and tests on your PR
    - Include a clear description of what your contribution adds
    - Reference any related issues

### Releasing (maintainers)

Every release has a codename. The release workflow reads it from `CODENAMES` and stops when the tag has no line there.

1. Choose a codename: one word, Kurdish or English, that fits a tool for vulnerable targets. Add a line `<tag> <name>` to `CODENAMES`, for example `v0.0.13 Kemîn  # Kurdish: ambush`.
2. Merge that change to `main`.
3. Tag the merged commit and push the tag: `git tag v0.0.13 upstream/main && git push upstream v0.0.13`.

The workflow creates the release with the title `v0.0.13 "Kemîn"` and uploads the binaries.

### Reporting Issues
If you find a bug or have a suggestion, please open an issue describing the problem or enhancement.

---
Happy Hacking!
