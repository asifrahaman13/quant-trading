# GitHub Automation

This folder contains GitHub Actions workflows and automation config for the Go scalping project.

## Workflows

- `workflows/ci.yml`: Go build/vet/test + UI lint/build + Docker image build checks
- `workflows/security.yml`: Trivy filesystem scan (uploads SARIF)

## Automation

- `dependabot.yml`: automated dependency updates (Go modules, npm UI, Docker, actions)
- `labeler.yml`: PR labels based on changed files

