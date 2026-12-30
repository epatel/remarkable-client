# remarkable-client

Talk with Claude Code by drawing on a reMarkable 1. Write or sketch, press **Send**, and Claude
answers on the tablet with text and pictures that you can draw on.

## Set up once

You need a Mac with `uv`, Go and Claude Code, and SSH key login to the tablet:

1. Connect the tablet by USB. Its root password is in its settings, on the licenses page.
2. `ssh-copy-id root@10.11.99.1`
3. Clone this repo, and run `make install` in it.

`make install` builds the drawing app and registers the tablet with Claude Code for all your
projects. Keep the folder, because the tablet runs from it. Run `make install` again if you move it
or pull a new version.

To use Wi-Fi too, put the addresses to try, in order, in a file `hosts.local` in this folder. Git
ignores it, and it also applies when you use the tablet from other projects:

```sh
echo "10.11.99.1,<tablet Wi-Fi address>" > hosts.local
```

## Use it

In any project, start Claude Code with this command and say "let's talk on the tablet":

```sh
claude --dangerously-load-development-channels server:remarkable
```

Plain `claude` works too, but then Claude only sees a drawing when it is waiting for one, not each
time you press Send. In this folder, `make start` builds and starts it for you.

- One session at a time can use the tablet.
- Drawings from all projects are saved in `drawings/` in this folder.
- To remove it from your projects: `make uninstall`

## Quizzes

`make quiz` runs a quiz from `quizzes/` on the tablet, without Claude. The questions are in Swedish.
Close the drawing app first if Claude has it open.

## License

MIT. See [LICENSE](LICENSE).
