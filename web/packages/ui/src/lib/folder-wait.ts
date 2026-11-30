/** Queue snapshots and refused starts share the daemon's plain folder-lock sentence. */
export function folderWaitingMessage(waitingFor: { title: string }): string {
  return `Waiting for ${waitingFor.title}, which is using this folder.`;
}
