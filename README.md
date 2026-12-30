# remarkable-client

Talk with Claude Code by drawing on a reMarkable 1. Write or sketch, press **Send**, and Claude
answers on the tablet with text and pictures that you can draw on.

## Set up once

You need a Mac with `uv`, Go and Claude Code, and SSH key login to the tablet:

1. Connect the tablet by USB. Its root password is in its settings, on the licenses page.
2. `ssh-copy-id root@10.11.99.1`
3. `make build`

To use Wi-Fi too, put the addresses to try, in order, in a file `hosts.local` in this folder. Git
ignores it, and it also applies when you use the tablet from other projects:

```sh
echo "10.11.99.1,<tablet Wi-Fi address>" > hosts.local
```

## Use it here

Run `make start` and say "let's talk on the tablet".

## Quizzes

`make quiz` runs a quiz from `quizzes/` on the tablet, without Claude. The questions are in Swedish.
Close the drawing app first if Claude has it open.

## Use it in another project

Start `claude` in the other project and paste this prompt, with `/path/to/remarkable-client`
changed to where this folder is:

```text
Connect this project to my reMarkable tablet. The tool for it is in
/path/to/remarkable-client (read its README.md and CLAUDE.md if
something fails; do not change files there).

1. If tablet/build/claude-draw is missing in that folder, run `make build` there.
2. Run this in the root of the current project. It registers the tool for me only, and adds no
   file to the project:
   claude mcp add --scope local remarkable -- uv run --quiet --script /path/to/remarkable-client/mac/server.py
3. Check it with `claude mcp get remarkable`. It must say that it is connected.
4. Tell me to quit and start again with this command, because new tools load at start:
   claude --dangerously-load-development-channels server:remarkable
   After that I say "let's talk on the tablet".
```

After that, only the start command in step 4 is needed. Plain `claude` works too, but then Claude
only sees a drawing when it is waiting for one, not each time you press Send.

- One session at a time can use the tablet.
- Drawings from all projects are saved in `drawings/` in this folder.
- To remove it from a project: `claude mcp remove --scope local remarkable`

## License

MIT. See [LICENSE](LICENSE).
