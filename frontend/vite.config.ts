/// <reference types="vitest/config" />
import { createReadStream, cpSync, existsSync, statSync } from "node:fs";
import { dirname, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig, type Plugin } from "vite";
import solid from "@solidjs/vite-plugin";

const rootDir = dirname(fileURLToPath(import.meta.url));
const excalidrawFontsDir = resolve(rootDir, "node_modules/@excalidraw/excalidraw/dist/prod/fonts");
const excalidrawFontsUrl = "/excalidraw/fonts/";
const pdfjsRootDir = resolve(rootDir, "node_modules/pdfjs-dist");
const pdfjsAssetDirs = ["cmaps", "standard_fonts", "wasm", "iccs"];
const pdfjsMimeTypes: Record<string, string> = {
  ".wasm": "application/wasm",
  ".mjs": "text/javascript",
  ".js": "text/javascript",
  ".ttf": "font/ttf",
  ".pfb": "application/octet-stream",
  ".icc": "application/octet-stream",
  ".bcmap": "application/octet-stream",
};

// Excalidraw resolves its fonts at runtime from window.EXCALIDRAW_ASSET_PATH.
// Serve them locally in dev and copy them into the build so the editor never
// depends on the default esm.sh CDN (and works under the app CSP offline).
function excalidrawFonts(): Plugin {
  let isBuild = false;
  let outDir = "";
  return {
    name: "excalidraw-self-hosted-fonts",
    enforce: "pre",
    configResolved(config) {
      isBuild = config.command === "build";
      outDir = resolve(config.root, config.build.outDir);
    },
    transform(code, id) {
      if (!id.replaceAll("\\", "/").includes("/@excalidraw/excalidraw/dist/prod/")) return null;
      if (!code.includes("ASSETS_FALLBACK_URL")) return null;
      // Excalidraw always appends its esm.sh fallback URL to each font's
      // @font-face sources. Chromium checks every URL against CSP, so keep the
      // fallback only when no self-hosted EXCALIDRAW_ASSET_PATH is configured.
      const fallback = "return r.push(new URL(n,jn.ASSETS_FALLBACK_URL)),r";
      const patched = code.replace(fallback, "return r.length?r:(r.push(new URL(n,jn.ASSETS_FALLBACK_URL)),r)");
      if (patched === code) {
        this.error("Excalidraw font fallback patch no longer matches; review the self-hosted font setup.");
      }
      return { code: patched, map: null };
    },
    configureServer(server) {
      server.middlewares.use(excalidrawFontsUrl, (req, res, next) => {
        const relativePath = decodeURIComponent((req.url ?? "").split("?")[0]).replace(/^\/+/, "");
        const filePath = resolve(excalidrawFontsDir, relativePath);
        if (!filePath.startsWith(excalidrawFontsDir + sep) || !existsSync(filePath) || !statSync(filePath).isFile()) {
          next();
          return;
        }
        res.setHeader("Content-Type", "font/woff2");
        res.setHeader("Cache-Control", "no-cache");
        createReadStream(filePath).pipe(res);
      });
    },
    closeBundle() {
      if (!isBuild) return;
      cpSync(excalidrawFontsDir, resolve(outDir, "excalidraw/fonts"), { recursive: true });
    },
  };
}

// PDF.js loads CMaps, standard fonts, ICC profiles and WASM decoders at runtime.
// Serve them locally in dev and copy them into the build so PDF previews work
// offline and under the app CSP without reaching an external CDN.
function pdfjsAssets(): Plugin {
  let isBuild = false;
  let outDir = "";
  return {
    name: "pdfjs-self-hosted-assets",
    enforce: "pre",
    configResolved(config) {
      isBuild = config.command === "build";
      outDir = resolve(config.root, config.build.outDir);
    },
    configureServer(server) {
      server.middlewares.use("/pdfjs/", (req, res, next) => {
        const relativePath = decodeURIComponent((req.url ?? "").split("?")[0]).replace(/^\/+/, "");
        const segments = relativePath.split("/");
        if (!pdfjsAssetDirs.includes(segments[0]) || segments.some((segment) => segment === "..")) {
          next();
          return;
        }
        const filePath = resolve(pdfjsRootDir, relativePath);
        if (!filePath.startsWith(pdfjsRootDir + sep) || !existsSync(filePath) || !statSync(filePath).isFile()) {
          next();
          return;
        }
        const extension = filePath.slice(filePath.lastIndexOf(".")).toLowerCase();
        res.setHeader("Content-Type", pdfjsMimeTypes[extension] ?? "application/octet-stream");
        res.setHeader("Cache-Control", "no-cache");
        createReadStream(filePath).pipe(res);
      });
    },
    closeBundle() {
      if (!isBuild) return;
      for (const dir of pdfjsAssetDirs) {
        cpSync(resolve(pdfjsRootDir, dir), resolve(outDir, "pdfjs", dir), { recursive: true });
      }
    },
  };
}

export default defineConfig({
  plugins: [solid(), excalidrawFonts(), pdfjsAssets()],
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.{ts,tsx}"],
  },
  server: {
    proxy: {
      "/api": {
        target: "http://127.0.0.1:8180",
        changeOrigin: false, // Preserve the browser origin for the backend CSRF check.
      },
    },
  },
  build: {
    outDir: "../backend/internal/web/dist",
    emptyOutDir: true,
    sourcemap: false,
  },
});
