# Approvals

Some catalog items need a yes before anything is created — for example items with GPUs or large disks. The authors
of the item decide that, and who may approve. Requests and decisions are on the **Approvals** page.

## Requesting

When approval is needed, the deploy page says so under *What you get* (with the approvers) and the button reads
**Request**. Sometimes only certain answers need approval — for example only when you pick a GPU; then the button
changes as you change that answer.

After **Request**:

- the app appears with status **Waiting for approval**; nothing exists on the cluster yet,
- your answers are stored, but no passwords or names are generated yet,
- the request shows under **Approvals → Your requests**.

To withdraw it, open the app and press **Cancel request**.

## Deciding

Approvers see requests under **Approvals → Waiting for you** (the tab shows a count). Each request shows who asked,
the catalog item and the answers in the same words as the form.

- **Approve** — optionally with a comment. The app is then deployed exactly as if the requester had pressed
  Deploy: with their answers, under their name, counted against their quota. If their quota no longer allows it,
  approving fails and says why.
- **Reject** — a comment is required; the requester sees it on the app (**Rejected**) and can remove the request.

Admins may approve any request.

## Good to know

- A changed app is checked again: if new answers would have needed approval and the old ones did not, the change is
  refused — deploy a new app and request it instead.
- Every request, approval and rejection is in the audit log.
