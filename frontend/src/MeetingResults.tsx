import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Play, Pause, Volume2, Maximize2, MoreVertical, Download,
  Paperclip, FileText, Info, Loader2
} from 'lucide-react';
import { tokenStorage } from './api';

interface MaterialsResponse {
  title?: string;
  description?: string;
  recordingUrl?: string;
  transcriptUrl?: string;
  protocolUrl?: string;
  transcript?: string;
  protocol?: string;
  status?: 'none' | 'pending' | 'processing' | 'done' | 'failed';
}

interface RecordingItem {
  id: string;
  link: string;
  startedAt: string;
  endedAt: string;
}

interface TranscriptRow {
  time: string;
  speaker: string;
  text: string;
}

interface SummaryData {
  main: string;
  keyPoints: string[];
}

const MAX_UPLOAD_GRACE_ATTEMPTS = 45; // ~90 секунд ожидания завершения Egress

const brandIcon = (
  <svg className="results-brand-icon" width="44" height="44" viewBox="0 0 44 44" fill="none" xmlns="http://www.w3.org/2000/svg">
    <path d="M8 0C5.87827 0 3.84344 0.842855 2.34315 2.34315C0.842855 3.84344 0 5.87827 0 8V36C0 38.1217 0.842855 40.1566 2.34315 41.6569C3.84344 43.1571 5.87827 44 8 44H36C38.1217 44 40.1566 43.1571 41.6569 41.6569C43.1571 40.1566 44 38.1217 44 36V8C44 5.87827 43.1571 3.84344 41.6569 2.34315C40.1566 0.842855 38.1217 0 36 0H8ZM7 15.522C7 14.392 7.916 13.478 9.046 13.478H24.046C25.3116 13.478 26.5254 13.9808 27.4203 14.8757C28.3152 15.7706 28.818 16.9844 28.818 18.25V28.478C28.818 29.606 27.902 30.522 26.772 30.522H11.772C10.5064 30.522 9.29261 30.0192 8.39769 29.1243C7.50276 28.2294 7 27.0156 7 25.75V15.522ZM35.364 14.022C35.516 13.9078 35.6968 13.8382 35.8862 13.8211C36.0756 13.804 36.266 13.8401 36.436 13.9253C36.6059 14.0105 36.7488 14.1415 36.8484 14.3034C36.9481 14.4653 37.0006 14.6519 37 14.842V29.158C37.0006 29.3481 36.9481 29.5347 36.8484 29.6966C36.7488 29.8585 36.6059 29.9895 36.436 30.0747C36.266 30.1599 36.0756 30.196 35.8862 30.1789C35.6968 30.1618 35.516 30.0922 35.364 29.978L31 26.702C30.7454 26.512 30.5386 26.2651 30.3963 25.9811C30.2539 25.6971 30.1798 25.3837 30.18 25.066V18.93C30.18 18.286 30.484 17.68 31 17.294L35.364 14.022Z" fillRule="evenodd" clipRule="evenodd" fill="#3474EC" />
  </svg>
);

function formatTime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return '0:00';
  const total = Math.floor(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) return `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
  return `${m}:${String(s).padStart(2, '0')}`;
}

function parseTranscript(raw: string): TranscriptRow[] {
  const text = (raw || '').trim();
  if (!text) return [];

  const lines = text.split(/\r?\n/).map((l) => l.trim()).filter(Boolean);
  const rows: TranscriptRow[] = [];

  for (const line of lines) {
    const bracketMatch = line.match(/^\[?(\d{1,2}:\d{2}(?::\d{2})?)\]?\s*[-–—]?\s*(.*)$/);
    if (bracketMatch) {
      const timeRaw = bracketMatch[1];
      const rest = bracketMatch[2].trim();
      const colonIdx = rest.indexOf(':');
      if (colonIdx > 0 && colonIdx < 60) {
        rows.push({
          time: timeRaw.length === 4 ? `0${timeRaw}` : timeRaw,
          speaker: rest.slice(0, colonIdx).trim(),
          text: rest.slice(colonIdx + 1).trim(),
        });
        continue;
      }
      rows.push({ time: timeRaw, speaker: '', text: rest });
      continue;
    }

    const speakerMatch = line.match(/^([^:\n]{1,60}):\s*(.+)$/);
    if (speakerMatch) {
      rows.push({
        time: '',
        speaker: speakerMatch[1].trim(),
        text: speakerMatch[2].trim(),
      });
    } else {
      rows.push({ time: '', speaker: '', text: line });
    }
  }
  return rows;
}

function parseProtocol(raw: string): SummaryData {
  const text = (raw || '').trim();
  if (!text) return { main: '', keyPoints: [] };

  const mainRe = /(?:^|\n)(?:#{1,4}\s*)?(?:\*{1,2})?Основное(?:\*{1,2})?:?\s*\n?([\s\S]*?)(?=\n(?:#{1,4}\s*)?(?:\*{1,2})?(?:Ключевые тезисы|Тезисы|Выводы)(?:\*{1,2})?:?|\n*$)/i;
  const keyRe = /(?:^|\n)(?:#{1,4}\s*)?(?:\*{1,2})?(?:Ключевые тезисы|Тезисы|Выводы)(?:\*{1,2})?:?\s*\n?([\s\S]*)$/i;

  const mainMatch = text.match(mainRe);
  const keyMatch = text.match(keyRe);

  const main = mainMatch?.[1]?.trim() || '';
  const keyRaw = keyMatch?.[1]?.trim() || '';

  const extractBullets = (src: string): string[] =>
    src
      .split(/\r?\n/)
      .map((l) => l.replace(/^[-*•\d.)]+\s*/, '').trim())
      .filter(Boolean);

  if (main || keyRaw) {
    const keyPoints = extractBullets(keyRaw);
    return {
      main: main || text,
      keyPoints: keyPoints.length ? keyPoints : extractBullets(main).slice(0, 4),
    };
  }

  const paragraphs = text.split(/\n{2,}/).map((p) => p.trim()).filter(Boolean);
  const first = paragraphs[0] || text;
  const rest = paragraphs.slice(1).join('\n');
  let keyPoints = extractBullets(rest);
  if (!keyPoints.length) {
    keyPoints = extractBullets(text).slice(0, 5);
  }
  return { main: first, keyPoints };
}

export default function MeetingResults() {
  const [materials, setMaterials] = useState<MaterialsResponse | null>(null);
  const [recordings, setRecordings] = useState<RecordingItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [activeTab, setActiveTab] = useState<'transcript' | 'summary'>('transcript');

  // Ожидание, пока Egress завершит запись и вставит строку в meeting_materials
  const [graceExhausted, setGraceExhausted] = useState(false);
  const uploadAttemptsRef = useRef(0);

  const videoRef = useRef<HTMLVideoElement>(null);
  const playerBoxRef = useRef<HTMLDivElement>(null);
  const [isPlaying, setIsPlaying] = useState(false);
  const [currentTime, setCurrentTime] = useState(0);
  const [duration, setDuration] = useState(0);
  const [volume, setVolume] = useState(80);
  const [rate, setRate] = useState(1);
  const [muted, setMuted] = useState(false);

  const pathParts = window.location.pathname.split('/').filter(Boolean);
  const linkToken = useMemo(() => {
    const idx = pathParts.indexOf('results');
    if (idx > 0) return pathParts[idx - 1];
    return pathParts[pathParts.length - 1];
  }, []);

  const apiBase = useMemo(
    () => (import.meta.env.VITE_API_URL || 'http://localhost:8080').replace(/\/+$/, ''),
    []
  );

  // Первичная загрузка
  useEffect(() => {
    let cancelled = false;

    const load = async () => {
      const jwt = tokenStorage.get();
      if (!linkToken) {
        setLoading(false);
        return;
      }
      const headers: Record<string, string> = jwt ? { Authorization: `Bearer ${jwt}` } : {};

      try {
        const [mRes, rRes] = await Promise.all([
          fetch(`${apiBase}/api/meetings/${linkToken}/materials`, { headers }),
          fetch(`${apiBase}/api/meetings/${linkToken}/recordings`, { headers }),
        ]);

        if (!cancelled) {
          if (mRes.ok) {
            const data: MaterialsResponse = await mRes.json();
            setMaterials(data);
          } else if (mRes.status === 404) {
            setMaterials({ status: 'none' });
          } else {
            setMaterials({ status: 'none' });
          }

          if (rRes.ok) {
            const raw = await rRes.json();
            const list: RecordingItem[] = Array.isArray(raw)
              ? raw
              : Array.isArray(raw?.recordings)
                ? raw.recordings
                : [];
            setRecordings(list);
          }
        }
      } catch {
        if (!cancelled) setMaterials({ status: 'none' });
      } finally {
        if (!cancelled) setLoading(false);
      }
    };

    load();

    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [linkToken, apiBase]);

  // Опрос: продолжаем, пока запись ещё не завершилась/Egress не догрузил файл,
  // и пока материалы в статусе pending/processing.
  useEffect(() => {
    if (loading) return;

    const status = materials?.status;
    if (status === 'done' || status === 'failed') return;

    const activeJob = status === 'pending' || status === 'processing';
    const waitingForStart = status === 'none' || !materials;

    if (waitingForStart && graceExhausted) return;

    const delay = activeJob ? 3000 : 2000;

    const id = window.setTimeout(async () => {
      if (waitingForStart) {
        uploadAttemptsRef.current += 1;
        if (uploadAttemptsRef.current >= MAX_UPLOAD_GRACE_ATTEMPTS) {
          setGraceExhausted(true);
        }
      }

      const jwt = tokenStorage.get();
      const headers: Record<string, string> = jwt ? { Authorization: `Bearer ${jwt}` } : {};
      try {
        const [mRes, rRes] = await Promise.all([
          fetch(`${apiBase}/api/meetings/${linkToken}/materials`, { headers }),
          fetch(`${apiBase}/api/meetings/${linkToken}/recordings`, { headers }),
        ]);
        if (mRes.ok) {
          setMaterials(await mRes.json());
        } else if (mRes.status === 404) {
          setMaterials({ status: 'none' });
        }
        if (rRes.ok) {
          const raw = await rRes.json();
          setRecordings(Array.isArray(raw) ? raw : Array.isArray(raw?.recordings) ? raw.recordings : []);
        }
      } catch {
        // ignore, следующий тик повторит
      }
    }, delay);

    return () => window.clearTimeout(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [materials, recordings.length, loading, graceExhausted, apiBase, linkToken]);

  const recordingUrl = materials?.recordingUrl || recordings[0]?.link || '';
  const transcriptText = materials?.transcript || '';
  const transcriptRows = useMemo(() => parseTranscript(transcriptText), [transcriptText]);
  const summary = useMemo(() => parseProtocol(materials?.protocol || ''), [materials?.protocol]);

  // Сброс состояния плеера при смене ссылки на запись
  useEffect(() => {
    setIsPlaying(false);
    setCurrentTime(0);
    setDuration(0);
  }, [recordingUrl]);

  useEffect(() => {
    const v = videoRef.current;
    if (!v) return;
    v.volume = volume / 100;
    v.muted = muted;
    v.playbackRate = rate;
  }, [volume, muted, rate, recordingUrl]);

  const togglePlay = () => {
    const v = videoRef.current;
    if (!v || !recordingUrl) return;
    if (v.paused) {
      v.play().then(() => setIsPlaying(true)).catch(() => {});
    } else {
      v.pause();
      setIsPlaying(false);
    }
  };

  const handleTimeUpdate = () => {
    const v = videoRef.current;
    if (!v) return;
    setCurrentTime(v.currentTime || 0);
  };

  const handleLoadedMetadata = () => {
    const v = videoRef.current;
    if (!v) return;
    setDuration(v.duration || 0);
  };

  const handleSeek = (val: number) => {
    const v = videoRef.current;
    if (!v) return;
    v.currentTime = val;
    setCurrentTime(val);
  };

  const cycleRate = () => {
    const rates = [1, 1.25, 1.5, 2];
    const next = rates[(rates.indexOf(rate) + 1) % rates.length] || 1;
    setRate(next);
  };

  const toggleFullscreen = () => {
    const el = playerBoxRef.current || videoRef.current;
    if (!el) return;
    if (document.fullscreenElement) {
      document.exitFullscreen().catch(() => {});
    } else {
      el.requestFullscreen().catch(() => {});
    }
  };

  const downloadTranscript = () => {
    const text = transcriptText || transcriptRows.map((r) =>
      `${r.time ? `[${r.time}] ` : ''}${r.speaker ? `${r.speaker}: ` : ''}${r.text}`
    ).join('\n');
    if (text) {
      const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `transcript-${linkToken || 'meeting'}.txt`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      return;
    }
    if (materials?.transcriptUrl) {
      window.open(materials.transcriptUrl, '_blank', 'noopener');
    }
  };

  const waitingForStart =
    (materials?.status === 'none' || !materials) && !graceExhausted;
  const isProcessing =
    loading ||
    waitingForStart ||
    materials?.status === 'pending' ||
    materials?.status === 'processing';

  return (
    <div className="results-page">
      <div className="results-brand">
        {brandIcon}
        <span className="results-brand-text">Цифровые дни</span>
      </div>

      <div className="results-heading">
        <h1>Результаты встречи</h1>
        <p>{materials?.title || materials?.description || 'Встреча завершена'}</p>
      </div>

      <div className="results-grid">
        {/* Запись встречи */}
        <section className="results-card results-recording-card">
          <div className="results-card-head">
            <div className="results-card-title">
              <span className="results-title-icon"><Play size={20} /></span>
              <h2>Запись встречи</h2>
            </div>
            {recordingUrl && (
              <a
                href={recordingUrl}
                download
                target="_blank"
                rel="noreferrer"
                className="results-download-link"
                title="Скачать запись"
              >
                <Download size={18} />
                <span>Скачать</span>
              </a>
            )}
          </div>

          <div className="results-player-box" ref={playerBoxRef}>
            {recordingUrl ? (
              <video
                key={recordingUrl}
                ref={videoRef}
                src={recordingUrl}
                className="results-video"
                playsInline
                onTimeUpdate={handleTimeUpdate}
                onLoadedMetadata={handleLoadedMetadata}
                onPlay={() => setIsPlaying(true)}
                onPause={() => setIsPlaying(false)}
                onEnded={() => setIsPlaying(false)}
                onClick={togglePlay}
              />
            ) : (
              <div className="results-player-empty">
                {isProcessing ? (
                  <>
                    <Loader2 size={40} className="results-spin" />
                    <span>Запись ещё обрабатывается…</span>
                  </>
                ) : (
                  <>
                    <Play size={44} />
                    <span>Запись недоступна</span>
                  </>
                )}
              </div>
            )}

            {recordingUrl && !isPlaying && (
              <button
                type="button"
                className="results-big-play"
                onClick={togglePlay}
                aria-label="Воспроизвести"
              >
                <Play size={26} fill="#3474EC" />
              </button>
            )}
          </div>

          <div className="results-player-controls">
            <button
              type="button"
              className="results-ctrl-btn"
              onClick={togglePlay}
              disabled={!recordingUrl}
              title={isPlaying ? 'Пауза' : 'Воспроизвести'}
            >
              {isPlaying ? <Pause size={18} fill="currentColor" /> : <Play size={18} fill="currentColor" />}
            </button>

            <span className="results-time">
              {formatTime(currentTime)} / {formatTime(duration)}
            </span>

            <input
              type="range"
              min={0}
              max={duration || 100}
              step={0.1}
              value={Math.min(currentTime, duration || 100)}
              onChange={(e) => handleSeek(Number(e.target.value))}
              disabled={!recordingUrl}
              className="results-progress"
              style={{
                background: `linear-gradient(90deg, #3474EC ${
                  duration ? (currentTime / duration) * 100 : 0
                }%, #D0D5DD ${duration ? (currentTime / duration) * 100 : 0}%)`,
              }}
            />

            <button
              type="button"
              className="results-ctrl-btn"
              onClick={() => setMuted((m) => !m)}
              title={muted ? 'Включить звук' : 'Выключить звук'}
            >
              <Volume2 size={18} />
            </button>

            <input
              type="range"
              min={0}
              max={100}
              value={volume}
              onChange={(e) => {
                const val = Number(e.target.value);
                setVolume(val);
                if (val > 0) setMuted(false);
              }}
              className="results-volume"
              style={{
                background: `linear-gradient(90deg, #3474EC ${volume}%, #D0D5DD ${volume}%)`,
              }}
            />

            <button
              type="button"
              className="results-rate-btn"
              onClick={cycleRate}
              title="Скорость воспроизведения"
            >
              {rate}x
            </button>

            <button
              type="button"
              className="results-ctrl-btn"
              onClick={toggleFullscreen}
              title="На весь экран"
            >
              <Maximize2 size={18} />
            </button>

            <button type="button" className="results-ctrl-btn" title="Ещё">
              <MoreVertical size={18} />
            </button>
          </div>
        </section>

        {/* Прикреплённые файлы */}
        <section className="results-card results-files-card">
          <div className="results-card-head">
            <div className="results-card-title">
              <span className="results-title-icon"><Paperclip size={20} /></span>
              <h2>Прикреплённые файлы</h2>
            </div>
          </div>
          <div className="results-files-empty">
            <span className="results-files-upload-icon">
              <Paperclip size={34} />
            </span>
          </div>
        </section>
      </div>

      {/* Нижний блок: транскрибация / сводка */}
      <section className="results-bottom-card">
        <div className="results-tabs-row">
          <div className="results-tabs">
            <button
              type="button"
              className={`results-tab ${activeTab === 'transcript' ? 'active' : ''}`}
              onClick={() => setActiveTab('transcript')}
            >
              <FileText size={18} />
              <span>Транскрибация</span>
            </button>
            <button
              type="button"
              className={`results-tab ${activeTab === 'summary' ? 'active' : ''}`}
              onClick={() => setActiveTab('summary')}
            >
              <FileText size={18} />
              <span>Краткая сводка</span>
            </button>
          </div>

          {activeTab === 'transcript' && (transcriptText || materials?.transcriptUrl) && (
            <button
              type="button"
              className="results-transcript-download"
              onClick={downloadTranscript}
              title="Скачать текст транскрибации"
            >
              <Download size={16} />
              <span>Скачать текст</span>
            </button>
          )}
        </div>

        <div className="results-tab-content">
          {activeTab === 'transcript' ? (
            transcriptRows.length > 0 ? (
              <div className="results-transcript-list">
                {transcriptRows.map((row, idx) => (
                  <div className="results-transcript-row" key={idx}>
                    {row.time && <span className="results-transcript-time">{row.time}</span>}
                    <p className="results-transcript-text">
                      {row.speaker && <strong>{row.speaker}: </strong>}
                      {row.text}
                    </p>
                  </div>
                ))}
              </div>
            ) : (
              <div className="results-empty-text">
                {isProcessing ? 'Транскрибация ещё обрабатывается…' : 'Транскрибация пока недоступна'}
              </div>
            )
          ) : (
            summary.main || summary.keyPoints.length > 0 ? (
              <div className="results-summary-grid">
                <div className="results-summary-box">
                  <div className="results-summary-title">
                    <Info size={18} />
                    <span>Основное</span>
                  </div>
                  <p className="results-summary-text">
                    {summary.main || '—'}
                  </p>
                </div>
                <div className="results-summary-divider" />
                <div className="results-summary-box">
                  <div className="results-summary-title">
                    <Info size={18} />
                    <span>Ключевые тезисы</span>
                  </div>
                  {summary.keyPoints.length > 0 ? (
                    <ul className="results-summary-list">
                      {summary.keyPoints.map((pt, i) => (
                        <li key={i}>{pt}</li>
                      ))}
                    </ul>
                  ) : (
                    <p className="results-summary-text">—</p>
                  )}
                </div>
              </div>
            ) : (
              <div className="results-empty-text">
                {isProcessing ? 'Краткая сводка ещё формируется…' : 'Краткая сводка пока недоступна'}
              </div>
            )
          )}
        </div>
      </section>
    </div>
  );
}