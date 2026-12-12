// Carrying a request (transactions or a sign-in) on a USB stick, from a
// browser. With the File System
// Access API (Chrome and Edge on the desktop) the request is written into
// the stick's folder and the signed file read straight back from it;
// elsewhere it is downloaded and the signed file picked by hand.
//
// Every function that opens a picker must be called from a click: browsers
// allow a picker only in answer to one.
import { FormatError, MAX_FILE_BYTES, TRANSFER_DIR } from "./format.ts";
import type { CarriedRequest } from "./session.ts";

/** Saves the request as a download, under its own file name. */
export function download(request: CarriedRequest) {
  const blob = new Blob([request.text], { type: "application/json" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = request.fileName;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

// The File System Access API. TypeScript's DOM types leave out the pickers
// and permission checks.
interface PickerOptions {
  id?: string;
  mode?: "read" | "readwrite";
  types?: { description: string; accept: Record<string, string[]> }[];
}
interface FolderAccess {
  showDirectoryPicker?(o: PickerOptions): Promise<FileSystemDirectoryHandle>;
  showOpenFilePicker?(o: PickerOptions): Promise<FileSystemFileHandle[]>;
}
type Permissioned = FileSystemDirectoryHandle & {
  queryPermission?(o: { mode: "read" | "readwrite" }): Promise<PermissionState>;
};

/**
 * Shared by every picker here, so each opens where the last one was used:
 * after the first time, on the transfer stick.
 */
const PICKER_ID = "lute-airgap";

const access = () => globalThis as unknown as FolderAccess;

/** Whether the request can be saved straight into a folder on the stick. */
export const canSaveToFolder = () => !!access().showDirectoryPicker;

/** The flag that turns the File System Access API on in Brave. */
export const BRAVE_FLAG = "brave://flags/#file-system-access-api";

/**
 * Whether this is Brave with the File System Access API turned off, as it
 * is by default. The user can turn it on (BRAVE_FLAG), so say how.
 */
export const braveWithoutFolders = () =>
  !canSaveToFolder() &&
  typeof navigator !== "undefined" &&
  "brave" in navigator;

function isAbort(err: unknown) {
  return err instanceof DOMException && err.name === "AbortError";
}

/**
 * Asks for the transfer stick's folder and writes the request there. The
 * user may pick the stick itself or its lute-airgap folder; the device looks
 * in both. Resolves with the folder, to read the signed file back from, or
 * undefined if the user closed the picker.
 */
export async function saveToFolder(
  request: CarriedRequest
): Promise<FileSystemDirectoryHandle | undefined> {
  let picked: FileSystemDirectoryHandle;
  try {
    picked = await access().showDirectoryPicker!({
      id: PICKER_ID,
      mode: "readwrite",
    });
  } catch (err) {
    if (isAbort(err)) return undefined;
    throw err;
  }
  let folder = picked;
  if (picked.name !== TRANSFER_DIR)
    folder = await picked.getDirectoryHandle(TRANSFER_DIR).catch(() => picked);
  const file = await folder.getFileHandle(request.fileName, { create: true });
  const out = await file.createWritable();
  await out.write(request.text);
  await out.close();
  return folder;
}

async function readIfThere(folder: FileSystemDirectoryHandle, name: string) {
  try {
    return await (await folder.getFileHandle(name)).getFile();
  } catch {
    return undefined;
  }
}

/**
 * A picked or found file's bytes, refused before reading when larger than
 * any file the device writes, so a huge file is never read into memory.
 */
export async function readFileBytes(file: Blob): Promise<Uint8Array> {
  if (file.size > MAX_FILE_BYTES)
    throw new FormatError(
      "This file is too big to be from the device",
      "too-big"
    );
  return new Uint8Array(await file.arrayBuffer());
}

/**
 * Removes the request's files from the stick. Until it expires, a signed
 * transaction can be sent by anyone holding the stick, and afterwards it is
 * still a record of the user's transactions. Best effort: a file left
 * behind can be deleted on the device.
 */
async function deleteRequestFiles(
  folder: FileSystemDirectoryHandle,
  request: CarriedRequest
) {
  const perm = await (folder as Permissioned).queryPermission?.({
    mode: "readwrite",
  });
  if (perm && perm !== "granted") return;
  // An interrupted signing can leave the unsigned file beside the signed.
  for (const name of [request.signedFileName, request.fileName])
    await folder.removeEntry(name).catch(() => undefined);
}

/**
 * Looks for the signed file in the folder the request was saved to, and
 * submits it, deleting it from the stick. Resolves false when there is
 * nothing to read there, as when the stick came back with a different drive
 * letter: the caller then lets the user pick the file. Throws FormatError if
 * the request is there but not signed yet, or the file does not answer it.
 */
export async function loadFromFolder(
  request: CarriedRequest,
  folder: FileSystemDirectoryHandle
): Promise<boolean> {
  // Asking again would use up the click that the file picker needs.
  const perm = await (folder as Permissioned).queryPermission?.({
    mode: "read",
  });
  if (perm && perm !== "granted") return false;
  const signed = await readIfThere(folder, request.signedFileName);
  if (signed) {
    await request.submit(await readFileBytes(signed));
    await deleteRequestFiles(folder, request);
    return true;
  }
  if (await readIfThere(folder, request.fileName))
    throw new FormatError(
      `${request.fileName} has not been signed yet. Take the transfer stick to the airgapped device and sign it there first.`,
      "unsigned"
    );
  return false;
}

/**
 * Lets the user pick a file from the device, starting where the request was
 * saved. Resolves with its text, or undefined if the picker was closed.
 * Without the File System Access API, it resolves null: fall back to an
 * <input type="file">.
 */
export async function pickFile(): Promise<string | null | undefined> {
  // Called on the window, not detached: a detached picker throws
  // "Illegal invocation".
  const win = access();
  if (!win.showOpenFilePicker) return null;
  try {
    const [handle] = await win.showOpenFilePicker({
      id: PICKER_ID,
      types: [
        {
          description: "Lute Airgap file",
          accept: { "application/json": [".json"] },
        },
      ],
    });
    const bytes = await readFileBytes(await handle!.getFile());
    try {
      return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    } catch {
      throw new FormatError("This file is not UTF-8 text", "unreadable");
    }
  } catch (err) {
    if (isAbort(err)) return undefined;
    throw err;
  }
}
