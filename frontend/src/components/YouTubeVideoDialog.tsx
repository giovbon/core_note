import { createSignal } from "solid-js";
import { Icon } from "./Icons";
import { Button, Dialog, IconButton } from "../ui";
import { parseYouTubeVideoId } from "../youtubeVideo";
import "./YouTubeVideoDialog.css";

export default function YouTubeVideoDialog(props: {
  onClose: () => void;
  onInsert: (videoId: string) => void;
}) {
  const [url, setUrl] = createSignal("");
  const [error, setError] = createSignal("");
  let urlInput: HTMLInputElement | undefined;
  let confirmed = false;

  function confirm(dialog: { close: (after?: () => void) => void }) {
    if (confirmed) return;
    const videoId = parseYouTubeVideoId(urlInput?.value ?? url());
    if (!videoId) {
      setError("Cole um link válido do YouTube.");
      return;
    }
    try {
      props.onInsert(videoId);
      confirmed = true;
      dialog.close();
    } catch {
      setError("Não foi possível inserir o vídeo nesta nota.");
    }
  }

  return (
    <Dialog
      class="youtube-video-dialog"
      labelledBy="youtube-video-title"
      onClose={props.onClose}
      render={(dialog) => (
        <form class="youtube-video-panel" onSubmit={(event) => {
          event.preventDefault();
          confirm(dialog);
        }}>
          <header class="youtube-video-header">
            <div class="youtube-video-symbol" aria-hidden="true">▶</div>
            <div class="youtube-video-heading">
              <h2 id="youtube-video-title" class="ds-dialog-title">Vídeo do YouTube</h2>
              <p class="ds-dialog-subtitle">Incorpore um vídeo diretamente nesta nota.</p>
            </div>
            <IconButton label="Fechar" onClick={() => dialog.close()}>
              <Icon name="x" size={18} />
            </IconButton>
          </header>

          <label class="youtube-video-label" for="youtube-video-url">Link do vídeo</label>
          <input
            id="youtube-video-url"
            class="youtube-video-url"
            ref={(element) => { urlInput = element; }}
            value={url()}
            onInput={(event) => { setUrl(event.currentTarget.value); setError(""); }}
            placeholder="https://www.youtube.com/watch?v=..."
            type="url"
            inputmode="url"
            autocomplete="url"
            autofocus
          />
          <p class={error() ? "youtube-video-hint youtube-video-hint-error" : "youtube-video-hint"}>
            {error() || "Aceita links de vídeos, Shorts e youtu.be. O progresso será salvo automaticamente."}
          </p>
          <footer class="youtube-video-actions">
            <Button variant="ghost" onClick={() => dialog.close()}>Cancelar</Button>
            <Button variant="primary" type="submit">Inserir vídeo</Button>
          </footer>
        </form>
      )}
    />
  );
}
