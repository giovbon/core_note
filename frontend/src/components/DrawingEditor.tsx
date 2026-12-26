import { onSettled } from "solid-js";
import { createElement } from "react";
import { createRoot } from "react-dom/client";
import { Excalidraw } from "@excalidraw/excalidraw";
import "@excalidraw/excalidraw/index.css";
import "./DrawingEditor.css";

interface Props {
  noteId: string;
  value: string;
  onChange: (value: string) => void;
  onError: (message: string) => void;
}

type Scene = {
  elements: unknown[];
  appState: { viewBackgroundColor?: string };
  files: Record<string, unknown>;
};

function readScene(value: string): Scene {
  if (!value.trim()) return { elements: [], appState: {}, files: {} };
  const scene = JSON.parse(value);
  if (!scene || !Array.isArray(scene.elements)) throw new Error("Cena de desenho inválida.");
  return { elements: scene.elements, appState: { viewBackgroundColor: scene.appState?.viewBackgroundColor }, files: scene.files ?? {} };
}

export default function DrawingEditor(props: Props) {
  let host: HTMLDivElement | undefined;
  onSettled(() => {
    if (!host) return;
    let initialData: Scene;
    try {
      initialData = readScene(props.value);
    } catch {
      props.onError("Não foi possível abrir o desenho: dados inválidos. O conteúdo não foi alterado.");
      return;
    }
    const root = createRoot(host);
    let last = props.value;
    root.render(createElement(Excalidraw, {
      initialData: initialData as never,
      langCode: "pt-BR",
      theme: "dark",
      autoFocus: false,
      onChange: (elements, appState, files) => {
        const next = JSON.stringify({
          elements,
          appState: { viewBackgroundColor: appState.viewBackgroundColor },
          files,
        });
        // Excalidraw emits an initial change when it mounts. Do not mark an
        // empty new note dirty merely because the editor initialized.
        if (!last && elements.length === 0 && Object.keys(files).length === 0) return;
        if (next === last) return;
        if (new TextEncoder().encode(next).length > 4 * 1024 * 1024) {
          props.onError("O desenho excede o limite de 4 MiB. Reduza o conteúdo antes de salvar.");
          return;
        }
        last = next;
        props.onChange(next);
      },
    }));
    return () => root.unmount();
  });
  return <section class="drawing-editor" aria-label="Editor de desenho"><div class="drawing-canvas" ref={host} /></section>;
}
