# Adapter: HTML file

Always available. It needs no account, no network and no tool.

Detect: nothing to detect.

Deliver: write `index.html` to the approved workspace (or, when the harness cannot write files, print
it in one fenced `html` block). Put images or data next to it only when the page needs them.

Report: say that it is an HTML file and has not been published, and give the path. Never silently
switch to another account or publisher.

This is the route for `DUMP_THIS_PUBLISHER=file`, the fallback when no publisher is available, and
the only safe route for internal material when no approved destination is available.
