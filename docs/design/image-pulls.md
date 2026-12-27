# Image pulls

Which images a pull refreshes, with which credential, and what a rate limit does.
Destructive guards, leases and update runs stay in
[images and updates](images-updates.md).

## Images of a stack

A stack pull and the pull before a redeploy leave out services with
`pull_policy: never` and images that a service of the same stack builds. The
redeploy also leaves services with a refresh window (`daily`, `weekly`,
`every_<duration>`) to the deploy, which pulls them once the window has passed. A
failed pull does not stop the others; the run names all failures.

## Several credentials for one registry

Before a pull the daemon is asked with each credential of the host for the
manifest, and the first that can read the image is used. With one credential nothing
is asked. An unusable credential, for example a token that cannot be decrypted,
is skipped when the host has another one, and never affects other registries. When a
host has only unusable credentials the pull is refused instead of continuing
anonymously.

## Rate limits

An update check that meets a rate limit is repeated only when the registry names a
wait of at most ten seconds. A longer or unknown wait ends the check at once,
because more attempts would only use up the limit. Pulls are not repeated.
