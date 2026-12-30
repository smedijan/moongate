# Moongate

![Glowing blue moongates across a moonlit pixel-art landscape](assets/moongate.webp)

Moongate is a CLI for managing repository inventories in a team's [home repository](https://www.aihero.dev/the-home-repo-pattern). It checks local workspace configuration and inventories, and helps discover and manage Git worktrees. It is an independent project, not a replacement for a team's home repository.

## Install

```sh
go install github.com/smedijan/moongate/cmd/moongate@latest
moongate --help
```

## Configuration

Moongate searches upwards from the current directory for `.config/local.yaml`, or uses the path in `MOONGATE_CONFIG`. For example:

```yaml
version: 1
workspaces:
  - name: team
    root: ~/git/team
    inventory: inventory
    github_account: example-user
```

The workspace root must exist. With a config in `.config/`, relative inventory paths are resolved from its parent directory. For a config elsewhere, use an absolute or `~/` inventory path. Inventory may be a YAML file or a directory of YAML files:

```yaml
area: Tools
organizations:
  - path: github.com/example
    description: Shared tools
    repositories:
      - name: example-repo
        description: An example repository
```

Organization paths are relative to the workspace root; repository names are relative to their organization. Inventory records can optionally specify a `path`, `group`, and `evidence`.

```sh
moongate check inventory
moongate check --json
moongate worktree list --repo /path/to/repository
moongate worktree clean --help
```

Checks are read-only; worktree cleanup is a separate command. Some worktree checks use GitHub CLI authentication and network access. Review cleanup candidates before removing anything.

## Development

Install [mise](https://mise.jdx.dev/), then run:

```sh
mise install
mise exec -- hk install
mise exec -- hk check --all
mise exec -- hk run pre-push
```

The last command includes security checks. CI runs the standard checks.

## License

GPL-3.0-only; see [LICENSE](LICENSE).
