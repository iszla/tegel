import { useCallback, useEffect, useRef, useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { Paperclip, X } from "lucide-react";
import { api, type Attachment, type Task } from "./api";
import { useCatalog } from "./catalog";
import { useNames } from "./people";

// Attachments lists a task's files; drop files on the block or pick them to
// upload (25 MiB each). Raster images preview; other files download.
export function Attachments({ task, editable, version }: { task: Task; editable: boolean; version: number }) {
  const { t } = useLingui();
  const { me } = useCatalog();
  const [files, setFiles] = useState<Attachment[]>([]);
  const [busy, setBusy] = useState(false);
  const [over, setOver] = useState(false);
  const [error, setError] = useState("");
  const picker = useRef<HTMLInputElement>(null);
  const name = useNames(files.map((f) => f.author));

  const load = useCallback(() => {
    api.attachments(task.id).then(setFiles, (e: Error) => setError(e.message));
  }, [task.id]);
  useEffect(load, [load, version]);

  const upload = async (list: File[]) => {
    if (list.length === 0) return;
    setBusy(true);
    try {
      await api.upload(task.id, list);
      setError("");
      load();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  if (!editable && files.length === 0) return null;
  return (
    <div
      className={over ? "drop over" : "drop"}
      onDragOver={(e) => {
        if (!editable || !e.dataTransfer.types.includes("Files")) return;
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        e.preventDefault();
        setOver(false);
        void upload([...e.dataTransfer.files]);
      }}
    >
      <div className="block-head">
        <h3>
          <Trans>Attachments</Trans>
        </h3>
        <span className="n">{files.length || ""}</span>
        {editable && (
          <div className="actions">
            <button type="button" className="btn btn-ghost" disabled={busy} onClick={() => picker.current?.click()}>
              <Paperclip className="ic" />
              {busy ? t`Uploading…` : t`Attach`}
            </button>
            <input ref={picker} type="file" multiple hidden onChange={(e) => void upload([...(e.target.files ?? [])]).then(() => (e.target.value = ""))} />
          </div>
        )}
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {files.length > 0 ? (
        <div className="files">
          {files.map((f) => {
            const image = f.contentType.startsWith("image/") && f.contentType !== "image/svg+xml";
            return (
              <div key={f.id} className="file">
                {image ? (
                  <img className="file-thumb" src={f.url} alt="" loading="lazy" />
                ) : (
                  <span className="file-thumb">{(f.name.split(".").pop() ?? "").slice(0, 4).toUpperCase() || "–"}</span>
                )}
                <div style={{ minWidth: 0, flex: 1 }}>
                  <a className="file-name" href={f.url} target={image ? "_blank" : undefined} rel="noreferrer" download={image ? undefined : f.name}>
                    {f.name}
                  </a>
                  <div className="muted" style={{ fontSize: 12 }}>
                    {name(f.author)} · {size(f.size)}
                  </div>
                </div>
                {editable && f.author === me.id && (
                  <button
                    type="button"
                    className="btn btn-ghost btn-icon"
                    aria-label={t`Delete ${f.name}`}
                    onClick={async () => {
                      if (!window.confirm(t`Delete ${f.name}?`)) return;
                      await api.deleteAttachment(f.id).catch((e: Error) => setError(e.message));
                      load();
                    }}
                  >
                    <X className="ic" />
                  </button>
                )}
              </div>
            );
          })}
        </div>
      ) : (
        editable && (
          <div className="drop-hint muted">
            <Trans>Drop files here.</Trans>
          </div>
        )
      )}
    </div>
  );
}

function size(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1 << 20) return `${Math.round(n / 1024)} KB`;
  return `${(n / (1 << 20)).toFixed(1)} MB`;
}
