# Playbooks

An optional, data-only plugin. It adds two skills and five slash commands. It does not start a process, and it does not change the built-in lead skill.

Enable it when you want a seat to work in playbooks. Leave it disabled and the default loop is unchanged. Disabling it takes the skills and commands off the next run. A run already started keeps what it loaded.

```sh
smind plugin install plugin-examples/playbooks
smind plugin enable playbooks
```

`install` leaves it disabled. `enable` prints a summary and asks you to confirm.

The skills are `playbooks:lead` and `playbooks:comment-pass`. On a provider that receives plugin skills, a new run sees them and applies them when the prompt asks. In the message box, `/bug`, `/feature`, `/visual`, `/checklist`, and `/comment-pass` insert a short prompt. Nothing is sent until you press send, so you can edit the text and use any profile you already have.

Attach `playbooks:lead` to a profile's skill list when you want that profile to carry it even if the provider does not take the shared preface. The plugin does not ship a profile, so it does not pick a provider or a permission mode for you.
