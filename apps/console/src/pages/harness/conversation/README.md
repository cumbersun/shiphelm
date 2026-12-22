# Conversation integration

The functional graph is copied from the accepted ISH adaptation of the internal Limen frontend, pinned in `source-manifest.json`. This is internal source reuse; original attribution and distribution rights remain unchanged. Utilities and their regression tests are retained. No runtime or UI code is imported from another frontend application.

Console owns the control primitives, Tabler icons, tokens, routing and theme. React stays at the Console's existing 18.3.1. Compatible libraries are pinned to the current workspace versions; Markdown math and image compression use the accepted ISH versions. Server runs, authorization, scoped history, attachments and artifacts remain owned by ISH/DSH.

`page.tsx` bridges the original bounded API, Cookie and in-memory CSRF. It preserves expert, thread, space, request ID, attachment IDs, resume cursor and original question/answer format. Anonymous access, arbitrary shell execution and remote model-image loads are not enabled. Browser navigation discards stale responses without cancelling a server-side operation or admitting it again.

The source tests cover fold/replay, rendering, cards, space directory, upload cleanup and conversation history. Bridge tests cover multipart headers and original scope. Browser checks use synthetic local data; Test SSO, deployed assets and actual Worker/model calls are separate acceptance steps.

Single-select clarification steps confirm on click: advance to the next question or submit the final answer using the original Q:/A: protocol. Multi-select, text and ranking keep explicit completion. Console owns the option controls and their checked feedback in both themes; generic conversation button styles must not override Console variants. An uncertain admission keeps the original request ID and locks the card until reconciled.
