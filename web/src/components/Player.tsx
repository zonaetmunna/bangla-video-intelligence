"use client";

/**
 * Video player.
 * - HLS / DASH: Shaka Player (loaded only when needed), with the side-loaded WebVTT tracks.
 *   Safari without MSE falls back to its native HLS.
 * - MP4: the plain <video> element with <track> elements (no Shaka needed).
 * The parent gets `seek(t)` through `handleRef` and the current time through `onTime`.
 */
import { useCallback, useEffect, useImperativeHandle, useRef, useState, type Ref } from "react";
import type { MediaSource, SubtitleTrack } from "@/lib/bundle";

export interface PlayerHandle {
  seek: (seconds: number, play?: boolean) => void;
}

interface Props {
  media: MediaSource | null;
  subtitles: SubtitleTrack[];
  title: string;
  poster?: string | null;
  defaultLang?: string;
  onTime: (seconds: number) => void;
  handleRef?: Ref<PlayerHandle>;
}

type Mode = "native" | "shaka";

export default function Player({ media, subtitles, title, poster, defaultLang = "bn", onTime, handleRef }: Props) {
  const videoRef = useRef<HTMLVideoElement>(null);
  const [mode, setMode] = useState<Mode>(media && media.kind !== "mp4" ? "shaka" : "native");
  const [error, setError] = useState<string | null>(media ? null : "This lecture has no video file.");

  // A seek asked for before the media is ready (deep link ?t=, early click) waits here.
  const ready = useRef(false);
  const pending = useRef<{ seconds: number; play: boolean } | null>(null);

  const apply = useCallback(
    (seconds: number, play: boolean) => {
      const video = videoRef.current;
      if (!video) return;
      video.currentTime = seconds;
      onTime(seconds);
      if (play) void video.play().catch(() => undefined); // autoplay may be blocked; that is fine
    },
    [onTime],
  );

  const markReady = useCallback(() => {
    ready.current = true;
    const p = pending.current;
    pending.current = null;
    if (p) apply(p.seconds, p.play);
  }, [apply]);

  useImperativeHandle(
    handleRef,
    () => ({
      seek(seconds, play = true) {
        if (ready.current) apply(seconds, play);
        else pending.current = { seconds, play };
      },
    }),
    [apply],
  );

  // Shaka for HLS / DASH.
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !media || media.kind === "mp4") return;
    ready.current = false;
    let cancelled = false;
    let destroy: (() => Promise<unknown>) | null = null;

    (async () => {
      const shaka = (await import("shaka-player")).default;
      if (cancelled) return;
      shaka.polyfill.installAll();
      if (!shaka.Player.isBrowserSupported()) {
        if (video.canPlayType("application/vnd.apple.mpegurl") && media.kind === "hls") {
          setMode("native");
          video.src = media.url;
          return;
        }
        setError("This browser cannot play this video stream.");
        return;
      }
      const player = new shaka.Player();
      destroy = () => player.destroy();
      try {
        await player.attach(video);
        // Start where a waiting seek wants to start; Shaka resets the time during load.
        await player.load(media.url, pending.current?.seconds);
        for (const t of subtitles) {
          await player.addTextTrackAsync(t.url, t.lang, "subtitles", "text/vtt", undefined, t.label);
        }
        // Shaka 5: selecting a text track also shows it (null hides captions).
        const tracks = player.getTextTracks();
        const pick = tracks.find((t) => t.language === defaultLang) ?? tracks[0];
        if (pick) player.selectTextTrack(pick);
        if (!cancelled) markReady();
      } catch (err) {
        if (!cancelled) setError(`The video could not be loaded (${(err as { code?: number }).code ?? "error"}).`);
      }
    })();

    return () => {
      cancelled = true;
      void destroy?.();
    };
  }, [media, subtitles, defaultLang, markReady]);

  return (
    <figure className="flex flex-col gap-2">
      <div className="relative overflow-hidden rounded-lg bg-black">
        <video
          ref={videoRef}
          className="aspect-video w-full"
          controls
          playsInline
          preload="metadata"
          crossOrigin="anonymous"
          poster={poster ?? undefined}
          aria-label={`Video: ${title}`}
          src={mode === "native" && media?.kind === "mp4" ? media.url : undefined}
          onLoadedMetadata={() => {
            if (mode === "native") markReady();
          }}
          onTimeUpdate={(e) => onTime(e.currentTarget.currentTime)}
          onSeeked={(e) => onTime(e.currentTarget.currentTime)}
          onError={() =>
            setError(
              "The video could not be loaded (file missing or format not supported). " +
                "The transcript, chapters, search and quiz still work. " +
                "For the SAMPLE video, run `pnpm sample:video` in web/.",
            )
          }
        >
          {mode === "native" &&
            subtitles.map((t) => (
              <track key={t.lang} kind="subtitles" src={t.url} srcLang={t.lang} label={t.label} default={t.lang === defaultLang} />
            ))}
        </video>
      </div>
      {error && (
        <p role="status" className="rounded-md border border-warn-border bg-warn-bg px-3 py-2 text-sm text-warn-fg">
          {error}
        </p>
      )}
    </figure>
  );
}
