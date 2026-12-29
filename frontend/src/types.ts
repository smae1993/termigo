export type Host = {
  id: string;
  name: string;
  address: string;
  port: number;
  user: string;
  fingerprint: string;
  auth: 'password' | 'key';
  keyPath: string;
};

export type HostKeyInfo = {
  keyType: string;
  fingerprint: string;
};

export type Container = {
  ID: string;
  Names: string;
  Image: string;
  State: string;
  Status: string;
  Ports: string;
};

export type Project = {
  Name: string;
  Status: string;
  ConfigFiles: string;
};

export type Tab =
  | 'overview'
  | 'tunnels'
  | 'stack'
  | 'terminal'
  | 'files'
  | 'containers'
  | 'compose'
  | 'images'
  | 'networks'
  | 'volumes'
  | 'stats';

export type ResourceTable = {
  columns: string[];
  rows: string[][];
};

export type FileEntry = {
  name: string;
  path: string;
  size: number;
  mode: string;
  directory: boolean;
  link: boolean;
  modified: string;
};

export type RemoteListing = {
  path: string;
  files: FileEntry[];
};

export type FileMetadata = {
  editable: boolean;
  editBlockedReason: string;
  metadataVerified: boolean;
  hardLinks: number;
  uid: number;
  gid: number;
  mode: string;
  hasAcl: boolean;
  hasXattr: boolean;
  immutable: boolean;
  warnings: string[];
};

export type RemoteDocument = {
  text: string;
  revision: string;
  metadata: FileMetadata;
};

export type TransferInfo = {
  id: string;
  hostId: string;
  direction: 'upload' | 'download';
  localPath: string;
  remotePath: string;
  bytes: number;
  totalBytes: number;
  status: 'queued' | 'running' | 'completed' | 'failed' | 'cancelled';
  error: string;
  startedAt: string;
  finishedAt: string;
};

export type OperationInfo = {
  id: string;
  hostId: string;
  kind: string;
  target: string;
  action: string;
  destructive: boolean;
  status: 'running' | 'completed' | 'failed' | 'cancelled';
  message: string;
  startedAt: string;
  finishedAt: string;
};

export type ConnectionInfo = {
  hostId: string;
  pooledSsh: number;
  terminals: number;
  tunnels: number;
  logStreams: number;
};

export type VaultInfo = {
  available: boolean;
  backend: string;
  message: string;
};

export type LogStreamChunk = {
  lines: string[];
  nextSeq: number;
  dropped: number;
  closed: boolean;
  error: string;
};

export type Tunnel = {
  id: string;
  hostId: string;
  local: string;
  remote: string;
};

export type ComposeSpec = {
  name: string;
  directory: string;
  files: string[];
};

export type DialogRequest = {
  title: string;
  message: string;
  confirmLabel?: string;
  danger?: boolean;
  inputLabel?: string;
  inputPlaceholder?: string;
  initialValue?: string;
  requireMatchText?: string;
  onConfirm: (inputValue: string) => void;
};
