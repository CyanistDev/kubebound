import { Anchor, Badge, Button } from "@mantine/core";
import { Link } from "react-router-dom";
import { quantityBytes } from "../format";
import type { Volume } from "../types";
import type { Column } from "./DataTable";

// Volume list columns, shared by the Storage page and the app page's Storage tab.

export const volumeKey = (v: Volume) => `${v.appId}/${v.name}`;
export const explorerPath = (v: Pick<Volume, "appId" | "name">) => `/storage/${v.appId}/${encodeURIComponent(v.name)}`;

export const volumeColumns: Column<Volume>[] = [
  { key: "name", name: "", header: "Volume", sort: (v) => v.name, render: (v) => <Anchor component={Link} to={explorerPath(v)} ff="monospace" size="sm">{v.name}</Anchor> },
  { key: "app", name: "App", sort: (v) => v.appName, render: (v) => <Anchor component={Link} to={`/apps/${v.appId}`} size="sm">{v.appName}</Anchor> },
  { key: "owner", name: "Owner", sort: (v) => v.ownerName, render: (v) => v.ownerName },
  { key: "size", name: "Size", sort: (v) => quantityBytes(v.size), render: (v) => v.size },
  { key: "phase", name: "Status", sort: (v) => v.phase, render: (v) => <Badge variant="light" color={v.phase === "Bound" ? "green" : "gray"}>{v.phase}</Badge> },
  { key: "class", name: "Storage class", sort: (v) => v.storageClass, off: true, render: (v) => v.storageClass },
  { key: "access", name: "Access", sort: (v) => v.accessModes.join(", "), off: true, render: (v) => v.accessModes.join(", ") },
  { key: "cluster", name: "Cluster", sort: (v) => `${v.cluster} / ${v.namespace}`, off: true, render: (v) => `${v.cluster} / ${v.namespace}` },
  { key: "open", name: "", header: "", render: (v) => <Button size="compact-xs" variant="default" component={Link} to={explorerPath(v)}>Open</Button> },
];

