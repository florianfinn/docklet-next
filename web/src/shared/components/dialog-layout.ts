// Source: docklet-next/docs/design/updates-ui.md
// Revision: 5cb649fa7d72146ff0a078f5d6c7ea5c5b3e8454
// Retrieved: 2026-10-26
// License: Apache-2.0
// Deviations: Original viewport bounds for update and image command dialogs (#231).

export const COMMAND_DIALOG_CONTENT = "min-w-0 max-h-[calc(100dvh-2rem)] overflow-y-auto [overflow-wrap:anywhere] [&>*]:min-w-0";

/**
 * One fixed frame for the update check and the run it starts: size depends on the viewport only,
 * so progress text never resizes the popup. The dialog's body is the scroll area.
 */
export const RUN_DIALOG_FRAME = "flex h-[min(36rem,calc(100dvh-2rem))] flex-col overflow-hidden [overflow-wrap:anywhere] sm:max-w-2xl";
