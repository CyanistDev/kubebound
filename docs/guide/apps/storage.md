# Storage

**Storage** in the menu lists the data volumes of your apps: the ones you own and the ones shared with you (admins
see every app's). Open a volume to browse its files, download them and upload new ones, without cluster access.
An app's own volumes are also on its page, in the **Storage** tab. (API: `/volumes` and
`/apps/{id}/volumes`; see [API keys and the API](api.md).)

## The list

| Column | Meaning |
|---|---|
| Volume | the volume's name; click it to open it |
| App | the app it belongs to |
| Owner | the app's owner |
| Size | how big the volume is |
| Status | *Bound* when it is ready to use |

More columns (storage class, access mode, cluster and namespace) are in the **Columns** menu.

## Browsing a volume

Click a folder to open it; the path on top takes you back. Each file has **Download**; a folder downloads as a
**.zip**, and **Download folder (.zip)** on top downloads the folder you are in (at the top, the whole volume).

With *operate* rights on the app (or as its owner) you can also:

- **Upload file** — puts one file in the folder you are in. When a file with that name is there, you are asked
  before it is replaced. The old file stays until the new one is complete; only when the volume has no room for
  both is it removed first, so a failed upload then leaves no file. The largest file you can upload is set by your admins (1 GiB unless they changed it).
- **New folder** — creates a folder.
- **Delete** — removes a file or folder. A folder with files in it is deleted only when you tick *Also delete
  everything in the folder*. Deleting cannot be undone.

With *view* rights you can browse and download only. Uploads, downloads and deletes are written to the audit log.

## Who owns the files

The files are read and written as the same user the app runs as, so the app can use what you upload and new files
look like its own. The line under the list says which user that is. When you open a volume, KubeBound starts a small helper next to the app for it; that takes a second or two. The helper is removed about two minutes after the last use, so nothing stays in the cluster; if you click again later on the same page, a new one starts by itself.

A volume that is in use by an app on one machine of the cluster can usually be opened only on that same machine;
KubeBound places the helper there. If a volume cannot be opened, the message says why — for example that the
volume is still busy elsewhere. Opening the volumes of an app whose volumes were kept after deleting works too.
