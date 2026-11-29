/** Queue snapshots and refused starts share the daemon's plain folder-lock sentence. */
export function folderWaitingMessage(waitingFor: { title: string }): string {
  return `Waiting for ${waitingFor.title}, which is using this folder.`;
}

export function isFolderWaitingMessage(message: string): boolean {
  return /^Waiting for .+, which is using this folder\.$/s.test(message);
}
