import { spawn, type ChildProcess } from "node:child_process";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { request, type APIRequestContext } from "@playwright/test";

export const E2E_PASSWORD = "e2e-password-1234";

export interface TestWorkspace {
  dataDir: string;
  dbPath: string;
  blobDir: string;
  cleanup(): void;
}

export interface TestServer {
  readonly baseURL: string;
  readonly port: number;
  readonly workspace: TestWorkspace;
  logs(): string;
  restart(): Promise<void>;
  stop(): Promise<void>;
  cleanup(): Promise<void>;
}

function projectRoot(): string {
  return process.env.E2E_ROOT
    ?? path.resolve(fileURLToPath(new URL("../../..", import.meta.url)));
}

function serverBinary(): string {
  const binary = process.env.E2E_SERVER_BINARY
    ?? path.join(projectRoot(), ".run", "e2e", "notes-core");
  if (!fs.existsSync(binary)) {
    throw new Error(`binário E2E não encontrado em ${binary}; execute npm run test:e2e para compilá-lo`);
  }
  return binary;
}

function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const probe = net.createServer();
    probe.unref();
    probe.once("error", reject);
    probe.listen(0, "127.0.0.1", () => {
      const address = probe.address();
      const port = typeof address === "object" && address ? address.port : 0;
      probe.close((error) => error ? reject(error) : resolve(port));
    });
  });
}

export function createTestWorkspace(prefix = "notes-core-e2e-"): TestWorkspace {
  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  const dbPath = path.join(dataDir, "notes.db");
  const blobDir = path.join(dataDir, "blobs");
  fs.mkdirSync(blobDir, { recursive: true, mode: 0o700 });
  return {
    dataDir,
    dbPath,
    blobDir,
    cleanup() {
      fs.rmSync(dataDir, { recursive: true, force: true });
    },
  };
}

async function waitForExit(child: ChildProcess, timeoutMs: number): Promise<boolean> {
  if (child.exitCode !== null || child.signalCode !== null) return true;
  return new Promise((resolve) => {
    let settled = false;
    const finish = (exited: boolean) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve(exited);
    };
    const timer = setTimeout(() => finish(false), timeoutMs);
    child.once("exit", () => finish(true));
    if (child.exitCode !== null || child.signalCode !== null) finish(true);
  });
}

export async function startTestServer(options: { workspace?: TestWorkspace; port?: number } = {}): Promise<TestServer> {
  const workspace = options.workspace ?? createTestWorkspace();
  const binary = serverBinary();
  let port = options.port ?? await freePort();
  let child: ChildProcess | null = null;
  let output = "";
  let stopped = false;

  async function launch(): Promise<void> {
    output += `\n--- start on 127.0.0.1:${port} ---\n`;
    const childProcess = spawn(binary, [
      "-addr", `127.0.0.1:${port}`,
      "-db", workspace.dbPath,
      "-blobs", workspace.blobDir,
    ], {
      env: {
        ...process.env,
        NOTES_AUTH_PASSWORD: E2E_PASSWORD,
        NOTES_EMBEDDING_WORKER: "off",
      },
      stdio: ["ignore", "pipe", "pipe"],
    });
    child = childProcess;
    childProcess.stdout?.on("data", (chunk) => { output += chunk.toString(); });
    childProcess.stderr?.on("data", (chunk) => { output += chunk.toString(); });

    const deadline = Date.now() + 15_000;
    while (Date.now() < deadline) {
      if (childProcess.exitCode !== null) {
        throw new Error(`servidor E2E encerrou com código ${childProcess.exitCode}:\n${output}`);
      }
      try {
        const response = await fetch(`http://127.0.0.1:${port}/api/health`, {
          signal: AbortSignal.timeout(500),
        });
        if (response.ok) return;
      } catch {
        // O servidor ainda está iniciando; tenta novamente.
      }
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
    await stop();
    throw new Error(`timeout aguardando /api/health do servidor E2E:\n${output}`);
  }

  async function stop(): Promise<void> {
    const childProcess = child;
    child = null;
    if (!childProcess || childProcess.exitCode !== null) return;
    childProcess.kill("SIGTERM");
    if (!(await waitForExit(childProcess, 5_000))) {
      childProcess.kill("SIGKILL");
      await waitForExit(childProcess, 2_000);
    }
  }

  await launch();

  return {
    get baseURL() {
      return `http://127.0.0.1:${port}`;
    },
    get port() {
      return port;
    },
    workspace,
    logs() {
      return output;
    },
    async restart() {
      await stop();
      await new Promise((resolve) => setTimeout(resolve, 50));
      await launch();
    },
    stop,
    async cleanup() {
      if (stopped) return;
      stopped = true;
      await stop();
      workspace.cleanup();
    },
  };
}

export async function authenticatedAPI(baseURL: string): Promise<APIRequestContext> {
  const context = await request.newContext({ baseURL });
  const response = await context.post("/api/auth/login", {
    data: { password: E2E_PASSWORD },
  });
  if (response.status() !== 204) {
    throw new Error(`login da API falhou (${response.status()}): ${await response.text()}`);
  }
  return context;
}
