// The stick's folder, as the File System Access API hands it over.
import { describe, expect, it } from "vitest";
import { createSigningRequest } from "../src/session.ts";
import { loadFromFolder, pickFile } from "../src/web.ts";
import { deviceSigns, falconAddr, pay, verifyFalcon } from "./helpers.ts";

function fakeFolder(perm: PermissionState = "granted") {
  const files = new Map<string, string>();
  const folder = {
    name: "lute-airgap",
    async queryPermission() {
      return perm;
    },
    async getFileHandle(name: string) {
      if (!files.has(name))
        throw new DOMException("not found", "NotFoundError");
      return { getFile: async () => new File([files.get(name)!], name) };
    },
    async removeEntry(name: string) {
      files.delete(name);
    },
  } as unknown as FileSystemDirectoryHandle;
  return { files, folder };
}

describe("loadFromFolder", () => {
  it("reads the signed file back, submits it and cleans up", async () => {
    const request = createSigningRequest([pay(falconAddr, 5)], [falconAddr], {
      verifyFalcon,
    });
    const { files, folder } = fakeFolder();

    // Nothing there: the caller falls back to a file picker.
    expect(await loadFromFolder(request, folder)).toBe(false);
    files.set(request.fileName, request.text);
    await expect(loadFromFolder(request, folder)).rejects.toThrow(
      /not been signed yet/
    );
    await expect(loadFromFolder(request, folder)).rejects.toMatchObject({
      code: "unsigned",
    });
    // Both names, as an interrupted signing on the device can leave them.
    files.set(request.signedFileName, await deviceSigns(request.text));
    expect(await loadFromFolder(request, folder)).toBe(true);
    expect((await request.result)[0]).toBeTruthy();
    expect([...files.keys()]).toEqual([]);
  });

  it("does not ask for access it lost, which would use up the click", async () => {
    const request = createSigningRequest([pay(falconAddr, 5)], [falconAddr], {
      verifyFalcon,
    });
    const { files, folder } = fakeFolder("prompt");
    files.set(request.signedFileName, await deviceSigns(request.text));
    expect(await loadFromFolder(request, folder)).toBe(false);
    expect(request.settled).toBe(false);
  });
});

describe("pickFile", () => {
  it("resolves null without the File System Access API", async () => {
    expect(await pickFile()).toBeNull();
  });

  it("calls the picker on the window, not detached", async () => {
    const g = globalThis as Record<string, unknown>;
    g.showOpenFilePicker = function (this: unknown) {
      // A detached call throws "Illegal invocation" in a browser.
      if (this !== globalThis) throw new TypeError("Illegal invocation");
      return Promise.resolve([
        { getFile: async () => new File(["hello"], "x.json") },
      ]);
    };
    try {
      expect(await pickFile()).toBe("hello");
    } finally {
      delete g.showOpenFilePicker;
    }
  });
});
