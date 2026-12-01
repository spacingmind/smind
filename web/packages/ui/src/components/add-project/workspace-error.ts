import { daemonSentence } from "@/lib/daemon-sentence"

/**
 * The Add-project dialog's error row: a plain sentence for a person (UAT
 * A-15). The daemon's refusals are accurate but worded for an operator --
 * `workspace.create: workspace path "/x/.nope": stat /x/.nope: no such file
 * or directory` -- so the known filesystem and workspace rules are mapped to
 * human wording, and anything else is still cleaned up by `daemonSentence`
 * (method/package labels dropped, one capitalised sentence). The folders and
 * the reason stay in the message; only the raw `stat`/`workspace path` shell
 * and internal prefixes go away.
 */
export function workspaceErrorMessage(message: string): string {
  const sentence = daemonSentence(message)
  const lower = sentence.toLowerCase()

  if (/no such file or directory|does not exist|cannot find the path/.test(lower)) {
    return "That folder doesn't exist on this host."
  }
  if (/parent folder .* is not a directory/.test(lower)) {
    return "The parent is a file, not a folder. Choose a folder to hold the new project."
  }
  if (/not a directory/.test(lower)) {
    return "That path is a file, not a folder."
  }
  if (/must be absolute/.test(lower)) {
    return "Use an absolute path, or start with ~."
  }
  if (/permission denied|operation not permitted/.test(lower)) {
    return "You don't have permission to open that folder."
  }
  if (/already a project|inside or contains another project/.test(lower)) {
    return "That folder is already a project, or overlaps another project."
  }
  if (/the filesystem root/.test(lower)) {
    return "The filesystem root can't be a project. Choose a folder inside it."
  }
  if (/your home folder itself or a folder that contains it/.test(lower)) {
    return "Choose a folder inside your home folder, not the home folder itself."
  }
  if (/smind's own data folder/.test(lower)) {
    return "sMind's own data folder can't be a project. Choose another folder."
  }
  return sentence
}
