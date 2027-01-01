import { Mark, mergeAttributes, Node } from "@tiptap/core";
import { Plugin } from "@tiptap/pm/state";
import { api } from "./api";

export function parseYouTubeVideoId(value: string): string | null {
  const input = value.trim();
  if (!input) return null;
  let url: URL;
  try {
    url = new URL(/^[a-z][a-z\d+.-]*:\/\//i.test(input) ? input : "https://" + input);
  } catch {
    return null;
  }
  if (url.protocol !== "https:" && url.protocol !== "http:") return null;
  const host = url.hostname.toLowerCase().replace(/^www\./, "");
  if (!["youtube.com", "m.youtube.com", "youtu.be", "youtube-nocookie.com"].includes(host)) return null;

  let id = "";
  if (host === "youtu.be") {
    id = url.pathname.split("/").filter(Boolean)[0] ?? "";
  } else if (url.pathname === "/watch") {
    id = url.searchParams.get("v") ?? "";
  } else {
    const match = /^\/(?:embed|shorts|live)\/([^/?#]+)/.exec(url.pathname);
    id = match?.[1] ?? "";
  }
  return /^[A-Za-z0-9_-]{11}$/.test(id) ? id : null;
}

export function parseVideoTimestamp(value: string): number | null {
  const parts = value.trim().split(":");
  if (parts.length !== 2 && parts.length !== 3) return null;
  if (!parts.every((part) => /^\d{1,3}$/.test(part))) return null;
  const numbers = parts.map(Number);
  if (numbers.some((part) => !Number.isSafeInteger(part) || part < 0)) return null;
  const seconds = numbers[numbers.length - 1];
  const minutes = numbers[numbers.length - 2];
  if (seconds > 59 || (parts.length === 3 && minutes > 59)) return null;
  return parts.length === 2
    ? minutes * 60 + seconds
    : numbers[0] * 3600 + minutes * 60 + seconds;
}

export function formatVideoTimestamp(totalSeconds: number): string {
  const safe = Math.max(0, Math.floor(Number.isFinite(totalSeconds) ? totalSeconds : 0));
  const hours = Math.floor(safe / 3600);
  const minutes = Math.floor((safe % 3600) / 60);
  const seconds = safe % 60;
  const two = (value: number) => String(value).padStart(2, "0");
  return hours > 0 ? hours + ":" + two(minutes) + ":" + two(seconds) : minutes + ":" + two(seconds);
}

interface YouTubePlayer {
  getCurrentTime(): number;
  getDuration(): number;
  seekTo(seconds: number, allowSeekAhead: boolean): void;
  playVideo(): void;
  destroy(): void;
}

interface YouTubePlayerAPI {
  Player: new (element: HTMLElement, options: {
    videoId?: string;
    playerVars?: Record<string, string | number>;
    events?: {
      onReady?: (event: { target: YouTubePlayer }) => void;
      onStateChange?: (event: { data: number; target: YouTubePlayer }) => void;
      onError?: (event: { data: number }) => void;
    };
  }) => YouTubePlayer;
  PlayerState: { PLAYING: number; PAUSED: number; ENDED: number };
}

declare global {
  interface Window {
    YT?: YouTubePlayerAPI;
    onYouTubeIframeAPIReady?: () => void;
  }
}

let playerApiPromise: Promise<YouTubePlayerAPI> | null = null;

function loadYouTubePlayerAPI(): Promise<YouTubePlayerAPI> {
  if (window.YT?.Player) return Promise.resolve(window.YT);
  if (playerApiPromise) return playerApiPromise;

  playerApiPromise = new Promise<YouTubePlayerAPI>((resolve, reject) => {
    const previousReady = window.onYouTubeIframeAPIReady;
    const script = document.createElement("script");
    script.src = "https://www.youtube.com/iframe_api";
    script.async = true;
    script.dataset.youtubeIframeApi = "true";
    window.onYouTubeIframeAPIReady = () => {
      previousReady?.();
      if (window.YT?.Player) resolve(window.YT);
      else reject(new Error("A API do player do YouTube não ficou disponível."));
    };
    script.onerror = () => reject(new Error("Não foi possível carregar o player do YouTube."));
    document.head.append(script);
  }).catch((error: unknown) => {
    playerApiPromise = null;
    throw error;
  });

  return playerApiPromise;
}

function createYouTubeVideoNode(getNoteId: () => string, onError?: (message: string) => void) {
  return Node.create({
    name: "youtubeVideo",
    group: "block",
    atom: true,
    draggable: true,
    selectable: true,
    addAttributes() {
      return {
        blockId: {
          default: null,
          parseHTML: (element) => element.getAttribute("data-video-block-id"),
        },
        videoId: {
          default: null,
          parseHTML: (element) => element.getAttribute("data-video-id"),
        },
      };
    },
    parseHTML() {
      return [{ tag: 'div[data-type="youtubeVideo"]' }];
    },
    renderHTML({ node, HTMLAttributes }) {
      return ["div", mergeAttributes(HTMLAttributes, {
        "data-type": "youtubeVideo",
        "data-video-block-id": String(node.attrs.blockId ?? ""),
        "data-video-id": String(node.attrs.videoId ?? ""),
        class: "youtube-video-placeholder",
      })];
    },
    addNodeView() {
      return ({ node }) => {
        const blockId = String(node.attrs.blockId ?? "");
        const videoId = String(node.attrs.videoId ?? "");
        const ownerNoteId = () => getNoteId();

        const wrapper = document.createElement("section");
        wrapper.className = "youtube-video";
        wrapper.dataset.type = "youtubeVideo";
        wrapper.dataset.videoBlockId = blockId;
        wrapper.contentEditable = "false";

        const frame = document.createElement("div");
        frame.className = "youtube-video-frame";
        const playerTarget = document.createElement("div");
        playerTarget.className = "youtube-video-player";
        playerTarget.setAttribute("aria-label", "Player do YouTube");
        frame.append(playerTarget);

        const footer = document.createElement("div");
        footer.className = "youtube-video-footer";
        const status = document.createElement("span");
        status.className = "youtube-video-status";
        status.textContent = "Carregando progresso…";
        const resumeButton = document.createElement("button");
        resumeButton.type = "button";
        resumeButton.className = "youtube-video-resume";
        resumeButton.hidden = true;
        resumeButton.textContent = "Voltar ao último ponto salvo";
        footer.append(status, resumeButton);
        wrapper.append(frame, footer);

        let player: YouTubePlayer | null = null;
        let playerReady = false;
        let progressLoaded = false;
        let initialPositionApplied = false;
        let destroyed = false;
        let preservingSavedProgress = false;
        let savedPositionSeconds = 0;
        let savedDurationSeconds = 0;
        let saveTimer: number | undefined;
        let saving = false;

        const stopSaving = () => {
          if (saveTimer !== undefined) window.clearInterval(saveTimer);
          saveTimer = undefined;
        };

        async function saveProgress() {
          if (!player || preservingSavedProgress || saving) return;
          const positionSeconds = Math.max(0, Math.floor(player.getCurrentTime() || 0));
          const durationSeconds = Math.max(0, Math.floor(player.getDuration() || 0));
          if (positionSeconds <= 0) return;
          saving = true;
          try {
            const saved = await api.updateYouTubeProgress(ownerNoteId(), blockId, {
              videoId,
              positionSeconds,
              durationSeconds,
            });
            savedPositionSeconds = saved.positionSeconds;
            savedDurationSeconds = saved.durationSeconds;
            status.textContent = "Progresso salvo em " + formatVideoTimestamp(savedPositionSeconds);
          } catch {
            status.textContent = "Vídeo em reprodução · progresso não sincronizado";
            onError?.("Não foi possível sincronizar o progresso do vídeo.");
          } finally {
            saving = false;
          }
        }

        const startSaving = () => {
          stopSaving();
          if (preservingSavedProgress) return;
          saveTimer = window.setInterval(() => void saveProgress(), 10000);
        };

        const applyInitialPosition = () => {
          if (!player || !playerReady || !progressLoaded || initialPositionApplied) return;
          initialPositionApplied = true;
          if (savedPositionSeconds > 0) {
            player.seekTo(savedPositionSeconds, true);
            status.textContent = "Último ponto salvo: " + formatVideoTimestamp(savedPositionSeconds);
          } else {
            status.textContent = "Progresso do vídeo será salvo automaticamente";
          }
        };

        const handleSeek = (event: Event) => {
          const detail = (event as CustomEvent<{ seconds?: number }>).detail;
          const seconds = Number(detail?.seconds);
          if (!Number.isFinite(seconds) || seconds < 0 || !player || !playerReady) return;
          if (!preservingSavedProgress) {
            const currentPosition = Math.max(0, Math.floor(player.getCurrentTime() || 0));
            const currentDuration = Math.max(0, Math.floor(player.getDuration() || 0));
            if (currentPosition > 0) {
              savedPositionSeconds = currentPosition;
              savedDurationSeconds = currentDuration;
              void saveProgress();
            }
          }
          preservingSavedProgress = savedPositionSeconds > 0;
          stopSaving();
          player.seekTo(seconds, true);
          player.playVideo();
          status.textContent = "Reprodução temporária em " + formatVideoTimestamp(seconds)
            + " · o último ponto salvo foi preservado";
          resumeButton.hidden = savedPositionSeconds <= 0;
          if (savedPositionSeconds > 0) {
            resumeButton.textContent = "Voltar ao ponto salvo (" + formatVideoTimestamp(savedPositionSeconds) + ")";
          }
        };

        const handleResume = () => {
          if (!player || !playerReady || savedPositionSeconds <= 0) return;
          preservingSavedProgress = false;
          player.seekTo(savedPositionSeconds, true);
          player.playVideo();
          resumeButton.hidden = true;
          status.textContent = "Continuando de " + formatVideoTimestamp(savedPositionSeconds);
          startSaving();
        };

        wrapper.addEventListener("core:youtube-seek", handleSeek);
        resumeButton.addEventListener("click", handleResume);

        void api.youtubeProgress(ownerNoteId(), blockId, videoId).then((progress) => {
          if (destroyed) return;
          savedPositionSeconds = progress.positionSeconds;
          savedDurationSeconds = progress.durationSeconds;
          progressLoaded = true;
          applyInitialPosition();
        }).catch(() => {
          if (destroyed) return;
          progressLoaded = true;
          status.textContent = "Progresso não disponível · reprodução normal";
          applyInitialPosition();
        });

        void loadYouTubePlayerAPI().then((youtube) => {
          if (destroyed) return;
          player = new youtube.Player(playerTarget, {
            videoId,
            playerVars: {
              enablejsapi: 1,
              origin: window.location.origin,
              rel: 0,
              playsinline: 1,
            },
            events: {
              onReady: (event) => {
                if (destroyed) return;
                player = event.target;
                const generatedFrame = frame.querySelector("iframe");
                if (generatedFrame) {
                  generatedFrame.title = "Vídeo do YouTube";
                  generatedFrame.referrerPolicy = "strict-origin-when-cross-origin";
                  generatedFrame.allow = "accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share";
                  generatedFrame.allowFullscreen = true;
                }
                playerReady = true;
                applyInitialPosition();
              },
              onStateChange: (event) => {
                if (event.data === youtube.PlayerState.PLAYING) {
                  if (!preservingSavedProgress) startSaving();
                } else if (event.data === youtube.PlayerState.PAUSED || event.data === youtube.PlayerState.ENDED) {
                  stopSaving();
                  if (!preservingSavedProgress) void saveProgress();
                }
              },
              onError: () => {
                status.textContent = "Este vídeo não permite reprodução incorporada.";
              },
            },
          });
        }).catch(() => {
          if (!destroyed) status.textContent = "Não foi possível carregar o player do YouTube.";
        });

        return {
          dom: wrapper,
          update(updatedNode: { type: { name: string }; attrs: Record<string, unknown> }) {
            return updatedNode.type.name === "youtubeVideo"
              && String(updatedNode.attrs.blockId ?? "") === blockId
              && String(updatedNode.attrs.videoId ?? "") === videoId;
          },
          stopEvent() {
            return true;
          },
          ignoreMutation() {
            return true;
          },
          destroy() {
            destroyed = true;
            stopSaving();
            if (!preservingSavedProgress) void saveProgress();
            wrapper.removeEventListener("core:youtube-seek", handleSeek);
            resumeButton.removeEventListener("click", handleResume);
            player?.destroy();
            player = null;
          },
        };
      };
    },
  });
}

function createVideoTimestampMark() {
  return Mark.create({
    name: "videoTimestamp",
    inclusive: false,
    addAttributes() {
      return {
        blockId: {
          default: null,
          parseHTML: (element) => element.getAttribute("data-video-block-id"),
        },
        seconds: {
          default: 0,
          parseHTML: (element) => Number(element.getAttribute("data-video-seconds") ?? 0),
        },
      };
    },
    parseHTML() {
      return [{ tag: 'a[data-video-block-id][data-video-seconds]' }];
    },
    renderHTML({ mark, HTMLAttributes }) {
      return ["a", mergeAttributes(HTMLAttributes, {
        href: "#",
        class: "video-timestamp-link",
        "data-video-block-id": String(mark.attrs.blockId ?? ""),
        "data-video-seconds": String(mark.attrs.seconds ?? 0),
        title: "Reproduzir a partir deste momento",
      }), 0];
    },
    addProseMirrorPlugins() {
      return [new Plugin({
        view(view) {
          let destroyed = false;
          queueMicrotask(() => {
            if (!destroyed && view.dom.isConnected) {
              view.dispatch(view.state.tr.setMeta("youtubeTimestampScan", true));
            }
          });
          return { destroy() { destroyed = true; } };
        },
        appendTransaction(transactions, _oldState, newState) {
          if (!transactions.some((transaction) => transaction.docChanged || transaction.getMeta("youtubeTimestampScan"))) return null;
          const markType = newState.schema.marks.videoTimestamp;
          if (!markType) return null;
          const transaction = newState.tr;
          let activeBlockId = "";

          newState.doc.descendants((node, position) => {
            if (node.type.name === "youtubeVideo") {
              activeBlockId = String(node.attrs.blockId ?? "");
              return false;
            }
            if (!node.isText || !node.text) return true;

            const existing = node.marks.find((mark) => mark.type === markType);
            const parent = newState.doc.resolve(position).parent;
            const inCode = parent.type.name === "codeBlock" || node.marks.some((mark) => mark.type.name === "code");
            if (inCode) {
              if (existing) transaction.removeMark(position, position + node.nodeSize, markType);
              return false;
            }

            const matches = [...node.text.matchAll(/\[(\d{1,3}:\d{2}(?::\d{2})?)\]/g)];
            if (matches.length === 0) {
              if (existing) transaction.removeMark(position, position + node.nodeSize, markType);
              return false;
            }

            for (const match of matches) {
              if (match.index === undefined) continue;
              const seconds = parseVideoTimestamp(match[1]);
              if (seconds === null) {
                if (currentMark) transaction.removeMark(position + match.index, position + match.index + match[0].length, markType);
                continue;
              }
              const from = position + match.index;
              const to = from + match[0].length;
              const currentMark = node.marks.find((mark) => mark.type === markType);
              if (!activeBlockId) {
                if (currentMark) transaction.removeMark(from, to, markType);
                continue;
              }
              if (currentMark?.attrs.blockId === activeBlockId && Number(currentMark.attrs.seconds) === seconds) continue;
              if (currentMark) transaction.removeMark(from, to, markType);
              transaction.addMark(from, to, markType.create({ blockId: activeBlockId, seconds }));
            }
            return false;
          });

          return transaction.docChanged ? transaction : null;
        },
      })];
    },
  });
}

export function createYouTubeVideoExtensions(getNoteId: () => string, onError?: (message: string) => void) {
  return [createYouTubeVideoNode(getNoteId, onError), createVideoTimestampMark()];
}
