# devrouter

Before reporting a change as done, run `scripts/verify`. It runs the checks for the files you changed (gofmt, go vet, Go tests, svelte-check, vitest) and shows only the failures, with the path of each full log. INCOMPLETE means a check could not run: say so instead of calling the change verified.
