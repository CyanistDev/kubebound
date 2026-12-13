import { Alert, Anchor, Breadcrumbs, Button, Checkbox, FileButton, Group, Modal, Stack, Text, TextInput, Tooltip } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { api, ApiError } from "../api";
import { showError } from "../notify";
import { crumbs, downloadURL, formatSize, joinPath, nameProblem } from "../storage";
import type { FileEntry, FileListing } from "../types";
import { DateCell, QueryState } from "./common";
import { DataTable, type Column } from "./DataTable";

const entryKey = (e: FileEntry) => e.name;

/**
 * Browse one volume of an app: open folders, download files (folders as .zip), and with operate rights upload,
 * create folders and delete. Files are read and written by a short-lived helper pod that runs as the app's own
 * user, so new files have the same owner as the app's files (docs/guide/apps/storage.md).
 */
export function StorageExplorer({ appId, volume }: { appId: string; volume: string }) {
  const [folder, setFolder] = useState("");
  const [deleting, setDeleting] = useState<FileEntry | null>(null);
  const [creating, setCreating] = useState(false);
  const [uploading, setUploading] = useState<string | null>(null);
  const queryClient = useQueryClient();
  const base = `/apps/${appId}/volumes/${encodeURIComponent(volume)}`;
  const key = ["files", appId, volume, folder];
  const listing = useQuery({
    queryKey: key,
    queryFn: () => api.get<FileListing>(`${base}/files?path=${encodeURIComponent(folder)}`),
    staleTime: 5000,
    // Each listing may start a helper pod: only a click does that, not returning to the browser window.
    refetchOnWindowFocus: false,
  });
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["files", appId, volume] });
  const canWrite = listing.data?.canWrite ?? false;

  const columns = useMemo<Column<FileEntry>[]>(() => [
    { key: "name", name: "", header: "Name", sort: (e) => e.name, render: (e) => e.dir
      ? <Anchor component="button" type="button" onClick={() => setFolder(joinPath(folder, e.name))}>{e.name}/</Anchor>
      : <Text span ff="monospace" size="sm">{e.name}{e.link ? " →" : ""}</Text> },
    { key: "size", name: "Size", sort: (e) => (e.dir ? null : e.size), render: (e) => (e.dir ? "" : formatSize(e.size)) },
    { key: "modified", name: "Modified", sort: (e) => e.modTime, render: (e) => <DateCell iso={e.modTime} /> },
    { key: "mode", name: "Permissions", sort: (e) => e.mode, off: true, render: (e) => <Text span ff="monospace" size="sm">{e.mode}</Text> },
    { key: "actions", name: "", header: "", render: (e) => (
      <Group gap="xs" wrap="nowrap" justify="flex-end">
        <Button size="compact-xs" variant="default" component="a" href={downloadURL(appId, volume, joinPath(folder, e.name))} download>
          {e.dir ? "Download .zip" : "Download"}
        </Button>
        {canWrite && <Button size="compact-xs" color="red" variant="light" onClick={() => setDeleting(e)}>Delete</Button>}
      </Group>
    ) },
  ], [appId, volume, folder, canWrite]);

  async function upload(file: File | null, overwrite = false) {
    if (!file) return;
    setUploading(file.name);
    try {
      await api.put(`${base}/files?path=${encodeURIComponent(joinPath(folder, file.name))}&overwrite=${overwrite}`, file);
      notifications.show({ color: "green", message: `${file.name} uploaded.` });
      refresh();
    } catch (error) {
      if (error instanceof ApiError && error.status === 409 && !overwrite && window.confirm(`${file.name} already exists. Replace it?`)) {
        await upload(file, true);
        return;
      }
      showError(error);
    } finally {
      setUploading(null);
    }
  }

  return (
    <Stack gap="sm">
      <Group justify="space-between" wrap="wrap" gap="xs">
        <Breadcrumbs separatorMargin={4}>
          {crumbs(volume, folder).map((c) => (
            <Anchor key={c.path} component="button" type="button" ff="monospace" size="sm" onClick={() => setFolder(c.path)}>{c.name}</Anchor>
          ))}
        </Breadcrumbs>
        <Group gap="xs">
          <Button size="xs" variant="default" component="a" href={downloadURL(appId, volume, folder)} download>Download folder (.zip)</Button>
          {canWrite && <Button size="xs" variant="default" onClick={() => setCreating(true)}>New folder</Button>}
          {canWrite && (
            <FileButton onChange={(f) => void upload(f)}>
              {(props) => <Button size="xs" loading={!!uploading} {...props}>Upload file</Button>}
            </FileButton>
          )}
          <Button size="xs" variant="subtle" onClick={() => void refresh()}>Refresh</Button>
        </Group>
      </Group>
      {uploading && <Text size="sm" c="dimmed">Uploading {uploading}… keep this page open.</Text>}
      <QueryState isLoading={listing.isLoading} error={listing.error}>
        {listing.data && (
          <>
            {listing.data.entries.length === 0
              ? <Text c="dimmed" size="sm">This folder is empty.</Text>
              : <DataTable id="files" columns={columns} rows={listing.data.entries} rowKey={entryKey} miw={560} />}
            {listing.data.runsAs && (
              <Tooltip label="The user and group the file helper runs as: the app's own, so new files belong to the app." multiline w={300}>
                <Text size="xs" c="dimmed" w="fit-content">Files are written as user {listing.data.runsAs}.</Text>
              </Tooltip>
            )}
          </>
        )}
      </QueryState>
      {creating && <NewFolderModal base={base} folder={folder} onClose={() => setCreating(false)} onDone={refresh} />}
      {deleting && <DeleteModal base={base} path={joinPath(folder, deleting.name)} entry={deleting} onClose={() => setDeleting(null)} onDone={refresh} />}
    </Stack>
  );
}

function NewFolderModal({ base, folder, onClose, onDone }: { base: string; folder: string; onClose: () => void; onDone: () => void }) {
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const problem = name ? nameProblem(name) : "";
  async function create() {
    setBusy(true);
    try {
      await api.post(`${base}/folders`, { path: joinPath(folder, name.trim()) });
      onDone();
      onClose();
    } catch (error) {
      showError(error);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal opened onClose={onClose} title="New folder">
      <Stack>
        <TextInput label="Name" value={name} onChange={(e) => setName(e.currentTarget.value)} error={problem} data-autofocus
          onKeyDown={(e) => { if (e.key === "Enter" && name && !problem) void create(); }} />
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose}>Cancel</Button>
          <Button onClick={() => void create()} loading={busy} disabled={!name || !!problem}>Create</Button>
        </Group>
      </Stack>
    </Modal>
  );
}

function DeleteModal({ base, path, entry, onClose, onDone }: { base: string; path: string; entry: FileEntry; onClose: () => void; onDone: () => void }) {
  const [recursive, setRecursive] = useState(false);
  const [busy, setBusy] = useState(false);
  async function remove() {
    setBusy(true);
    try {
      await api.delete(`${base}/files?path=${encodeURIComponent(path)}&recursive=${recursive}`);
      onDone();
      onClose();
    } catch (error) {
      showError(error);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal opened onClose={onClose} title={`Delete ${entry.name}${entry.dir ? "/" : ""}?`}>
      <Stack>
        <Alert color="red" variant="light">This cannot be undone: the {entry.dir ? "folder" : "file"} is removed from the volume.</Alert>
        {entry.dir && <Checkbox label="Also delete everything in the folder" checked={recursive} onChange={(e) => setRecursive(e.currentTarget.checked)} />}
        <Group justify="flex-end">
          <Button variant="default" onClick={onClose}>Cancel</Button>
          <Button color="red" onClick={() => void remove()} loading={busy}>Delete</Button>
        </Group>
      </Stack>
    </Modal>
  );
}
