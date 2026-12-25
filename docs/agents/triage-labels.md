# Triage Labels

The skills speak in terms of five canonical triage roles. This file maps those roles to the values used in this repo's issue files.

Triage state is the `Status:` line near the top of each file under `docs/agents/<feature>/issues/`. Category is the `Category:` line beside it, holding `bug` or `enhancement`.

| Role in the skills | `Status:` value   | Meaning                                  |
| ------------------ | ----------------- | ---------------------------------------- |
| `needs-triage`     | `needs-triage`    | Maintainer needs to evaluate this issue  |
| `needs-info`       | `needs-info`      | Waiting on reporter for more information |
| `ready-for-agent`  | `ready-for-agent` | Fully specified, ready for an AFK agent  |
| `ready-for-human`  | `ready-for-human` | Requires human implementation            |
| `wontfix`          | `wontfix`         | Will not be actioned                     |

When a skill mentions a role (e.g. "apply the AFK-ready triage label"), write the corresponding `Status:` value from this table.

Edit the middle column to match whatever vocabulary the issue files actually use.
