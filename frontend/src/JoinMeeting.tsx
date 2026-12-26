import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronLeft, ChevronDown, Video, VideoOff, Mic, MicOff, Volume2,
  LogIn, UserRound, Check, Info, MessageSquare,
  Monitor, Users, Headphones, X, Search, Send, Paperclip, Crown,
  HelpCircle, Phone
} from 'lucide-react';
import {
  Room, RoomEvent, Track,
  RemoteTrack, RemoteTrackPublication, RemoteParticipant,
  LocalTrackPublication, TrackPublication,
} from 'livekit-client';
import { tokenStorage } from './api';

// Страница подключения: /meetings/:linkToken
interface Meeting {
  id: string;
  title: string;
  description?: string;
  date: string;
  time: string;
  host: string;
  participants: number;
  status: 'upcoming' | 'scheduled' | 'completed';
  dateTime?: string;
}

interface ChatMessage {
  id?: string;
  channel: 'chat' | 'questions';
  author: { id: string; displayName: string; role: string };
  text: string;
  createdAt?: string;
}

interface Participant {
  id: string;
  name: string;
  role: 'host' | 'you' | 'member';
  isHost: boolean;
  canShareScreen: boolean;
  micOn: boolean;
  camOn: boolean;
}

interface BackendParticipant {
  id: string;
  displayName: string;
  role: string;
  isHost: boolean;
  canShareScreen: boolean;
  micOn?: boolean;
  camOn?: boolean;
}

type DeviceState = 'loading' | 'ready' | 'denied' | 'missing' | 'error';
type MicTestState = 'idle' | 'recording' | 'playing' | 'done' | 'error';
type RecordState = 'idle' | 'recording' | 'finished';

interface RemoteMediaItem {
  sid: string;
  track: RemoteTrack;
  participantId: string;
  participantName: string;
  kind: 'cam' | 'mic';
  muted: boolean;
}

const STORAGE_SETTINGS = 'awareness-days-device-settings';
// Магическая строка в чате — сигнал «встреча завершена ведущим».
// Backend просто рассылает её всем в комнате через hub.Broadcast.
// Гости в onmessage ловят её и уходят на /role.
const MEETING_ENDED_SENTINEL = '__AWARENESS_MEETING_ENDED__';

function errToState(e: unknown): DeviceState {
  const name = (e as { name?: string })?.name;
  if (name === 'NotAllowedError' || name === 'SecurityError') return 'denied';
  if (name === 'NotFoundError' || name === 'OverconstrainedError') return 'missing';
  return 'error';
}

/* ---------- Выбор устройства ---------- */
function DeviceSelect(props: {
  value: string;
  devices: MediaDeviceInfo[];
  onChange: (id: string) => void;
  fallback: string;
  disabled?: boolean;
}) {
  const { value, devices, onChange, fallback, disabled } = props;
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const onDown = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false); };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, []);
  const current = devices.find((d) => d.deviceId === value);
  const label = current?.label || fallback;
  return (
    <div className="join-select" ref={ref}>
      <button
        type="button"
        className="form-input join-select-trigger"
        disabled={disabled}
        onClick={() => setOpen((o) => !o)}
      >
        <span className="join-select-label">{label}</span>
        <ChevronDown size={20} className={`join-select-chevron ${open ? 'open' : ''}`} />
      </button>
      {open && (
        <div className="join-menu">
          {(devices.length ? devices : [{ deviceId: '', label: fallback } as MediaDeviceInfo]).map((d) => (
            <button
              key={d.deviceId || 'default'}
              type="button"
              className={`join-menu-item ${d.deviceId === value ? 'selected' : ''}`}
              onClick={() => { onChange(d.deviceId); setOpen(false); }}
            >
              <span className="join-menu-item-label">{d.label || fallback}</span>
              {d.deviceId === value && <Check size={16} className="join-menu-check" />}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/* ---------- Переключатель ---------- */
function Toggle(props: { checked: boolean; onChange: (v: boolean) => void; label: string; disabled?: boolean }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={props.checked}
      disabled={props.disabled}
      className={`join-switch ${props.checked ? 'on' : ''}`}
      onClick={() => props.onChange(!props.checked)}
    >
      <span className="join-switch-knob" />
    </button>
  );
}

/* ---------- Индикатор уровня микрофона ---------- */
function LevelMeter({ level, active }: { level: number; active: boolean }) {
  const HEIGHTS = [8, 14, 20, 32, 24, 16, 12, 20, 14, 8];
  const lit = active ? Math.round(level * HEIGHTS.length) : 0;
  return (
    <div className="join-wave" aria-hidden="true">
      {HEIGHTS.map((h, i) => (
        <span key={i} className={`join-wave-bar ${i < lit ? 'lit' : ''}`} style={{ height: h }} />
      ))}
    </div>
  );
}

/* ---------- Удалённое видео ---------- */
function RemoteVideo({ track, className }: { track: RemoteTrack; className?: string }) {
  const ref = useRef<HTMLVideoElement>(null);

  useEffect(() => {
    const el = ref.current;
    if (!el || !track) return;
    try {
      track.attach(el);
      el.play().catch(() => {});
    } catch (e) {
      console.warn('[RemoteVideo] attach failed', e);
    }
    return () => {
      try { track.detach(el); } catch { /* ignore */ }
    };
  }, [track]);

  return <video ref={ref} autoPlay playsInline className={className} />;
}

/* ---------- Удалённое аудио ---------- */
function RemoteAudio({ track, muted, volume }: { track: RemoteTrack; muted: boolean; volume: number }) {
  const ref = useRef<HTMLAudioElement>(null);

  useEffect(() => {
    const el = ref.current;
    if (!el || !track) return;
    try {
      track.attach(el);
      el.muted = muted;
      el.volume = Math.max(0, Math.min(1, volume / 100));
      el.play().catch(() => {});
    } catch (e) {
      console.warn('[RemoteAudio] attach failed', e);
    }
    return () => {
      try { track.detach(el); } catch { /* ignore */ }
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [track]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.muted = muted;
    el.volume = Math.max(0, Math.min(1, volume / 100));
    if (!muted) el.play().catch(() => {});
  }, [muted, volume]);

  return <audio ref={ref} autoPlay playsInline style={{ display: 'none' }} />;
}

function JoinMeeting() {
  const [user, setUser] = useState({ id: '', displayName: 'Пользователь', role: 'member' });
  const [meeting, setMeeting] = useState<Meeting | null>(null);

  // --- Чат и Участники ---
  const [chatOpen, setChatOpen] = useState(false);
  const [participantsOpen, setParticipantsOpen] = useState(false);
  const [chatTab, setChatTab] = useState<'chat' | 'questions'>('chat');
  const [chatMessages, setChatMessages] = useState<ChatMessage[]>([]);
  const [chatInput, setChatInput] = useState('');
  const [searchQuery, setSearchQuery] = useState('');
  const [rawParticipants, setRawParticipants] = useState<BackendParticipant[]>([]);
  const wsRef = useRef<WebSocket | null>(null);

  // Устройства
  const [cams, setCams] = useState<MediaDeviceInfo[]>([]);
  const [mics, setMics] = useState<MediaDeviceInfo[]>([]);
  const [speakers, setSpeakers] = useState<MediaDeviceInfo[]>([]);
  const [camId, setCamId] = useState('');
  const [micId, setMicId] = useState('');
  const [speakerId, setSpeakerId] = useState('');

  // Состояния потоков
  const [camState, setCamState] = useState<DeviceState>('loading');
  const [micState, setMicState] = useState<DeviceState>('loading');
  const [camOn, setCamOn] = useState(true);
  const [micOn, setMicOn] = useState(true);
  const [volume, setVolume] = useState(60);
  const [level, setLevel] = useState(0);
  const [testing, setTesting] = useState(false);
  const [micTest, setMicTest] = useState<MicTestState>('idle');

  // Комната
  const [joining, setJoining] = useState(false);
  const [joined, setJoined] = useState(false);
  const [elapsed, setElapsed] = useState(0);
  const [soundOn, setSoundOn] = useState(true);
  const [videoStream, setVideoStream] = useState<MediaStream | null>(null);
  const [audioStream, setAudioStream] = useState<MediaStream | null>(null);

  // Запись
  const [recordState, setRecordState] = useState<RecordState>('idle');
  const [recordBusy, setRecordBusy] = useState(false);

  // Демонстрация экрана
  const [sharing, setSharing] = useState(false);
  const [screenStream, setScreenStream] = useState<MediaStream | null>(null);
  const [remoteScreen, setRemoteScreen] = useState<{ stream: MediaStream; participantId: string; participantName: string } | null>(null);
  const [remoteMedia, setRemoteMedia] = useState<RemoteMediaItem[]>([]);
  const [lkRoom, setLkRoom] = useState<Room | null>(null);
  const [tokenCanShare, setTokenCanShare] = useState(false);

  const previewRef = useRef<HTMLVideoElement>(null);
  const roomVideoRef = useRef<HTMLVideoElement>(null);
  const screenVideoRef = useRef<HTMLVideoElement>(null);
  const remoteScreenVideoRef = useRef<HTMLVideoElement>(null);
  const videoStreamRef = useRef<MediaStream | null>(null);
  const audioStreamRef = useRef<MediaStream | null>(null);
  const screenStreamRef = useRef<MediaStream | null>(null);
  const screenPubRef = useRef<LocalTrackPublication | null>(null);
  const camPubRef = useRef<LocalTrackPublication | null>(null);
  const micPubRef = useRef<LocalTrackPublication | null>(null);
  const lkRoomRef = useRef<Room | null>(null);
  const micOnRef = useRef(true);
  const camOnRef = useRef(true);
  const volumeRef = useRef(60);
  const chatEndRef = useRef<HTMLDivElement>(null);
  const mediaSyncChainRef = useRef<Promise<void>>(Promise.resolve());
  const isHostRef = useRef(false);
  // Защита от повторного срабатывания: хост сам только что отправил сентинел,
  // он получит своё же сообщение обратно через hub.Broadcast — не должен уйти на /role.
  const isEndingRef = useRef(false);
  const micRecRef = useRef<MediaRecorder | null>(null);
  const micTestAudioRef = useRef<HTMLAudioElement | null>(null);

  const sinkSupported = typeof HTMLAudioElement !== 'undefined' && 'setSinkId' in HTMLAudioElement.prototype;

  useEffect(() => { micOnRef.current = micOn; }, [micOn]);
  useEffect(() => { camOnRef.current = camOn; }, [camOn]);
  useEffect(() => { volumeRef.current = volume; }, [volume]);

  // Агрегируем mute-статус по каждому remote-участнику из remoteMedia
  const remoteStatus = useMemo(() => {
    const result: Record<string, { mic: boolean; cam: boolean }> = {};
    for (const item of remoteMedia) {
      if (!result[item.participantId]) result[item.participantId] = { mic: false, cam: false };
      if (item.kind === 'mic') result[item.participantId].mic = !item.muted;
      if (item.kind === 'cam') result[item.participantId].cam = !item.muted;
    }
    return result;
  }, [remoteMedia]);

  // Список участников с корректными локальными/удалёнными статусами
  const participants = useMemo<Participant[]>(() => {
    const camReadyLocal = camState === 'ready';
    const micReadyLocal = micState === 'ready';
    return rawParticipants.map((p): Participant => {
      const isSelf = p.id === user.id;
      const r = remoteStatus[p.id];
      return {
        id: p.id,
        name: p.displayName,
        role: isSelf ? 'you' : p.isHost ? 'host' : 'member',
        isHost: p.isHost,
        canShareScreen: p.canShareScreen,
        micOn: isSelf ? (micOn && micReadyLocal) : !!r?.mic,
        camOn: isSelf ? (camOn && camReadyLocal) : !!r?.cam,
      };
    });
  }, [rawParticipants, user.id, micOn, micState, camOn, camState, remoteStatus]);

  const hostId = useMemo(
    () => rawParticipants.find((p) => p.isHost)?.id,
    [rawParticipants],
  );

  const selfParticipant = useMemo(
    () => rawParticipants.find((p) => p.id === user.id),
    [rawParticipants, user.id],
  );
  const canShareScreen = selfParticipant?.canShareScreen ?? tokenCanShare;
  const isHost = selfParticipant?.isHost ?? tokenCanShare;

  useEffect(() => {
    isHostRef.current = isHost;
  }, [isHost]);

  // Тумблер камеры: mute/unmute LiveKit-публикации (не MediaStreamTrack.enabled)
  useEffect(() => {
    const pub = camPubRef.current;
    if (!pub?.track) return;
    if (camOn) void pub.track.unmute().catch(() => {});
    else void pub.track.mute().catch(() => {});
  }, [camOn]);

  // Тумблер микрофона: mute/unmute LiveKit-публикации
  useEffect(() => {
    const pub = micPubRef.current;
    if (!pub?.track) return;
    if (micOn) void pub.track.unmute().catch(() => {});
    else void pub.track.mute().catch(() => {});
  }, [micOn]);

  // Сериализованная синхронизация локальных треков с LiveKit
  const requestMediaSync = () => {
    mediaSyncChainRef.current = mediaSyncChainRef.current
      .then(async () => {
        const room = lkRoomRef.current;
        if (!room || !joined) return;

        // Камера
        const vTrack = videoStreamRef.current?.getVideoTracks()[0] ?? null;
        const curCamPub = camPubRef.current;

        if (vTrack && camState === 'ready') {
          if (curCamPub && curCamPub.track?.mediaStreamTrack !== vTrack) {
            camPubRef.current = null;
            if (curCamPub.track) {
              await room.localParticipant.unpublishTrack(curCamPub.track).catch(() => {});
            }
          }
          if (!camPubRef.current) {
            try {
              const pub = await room.localParticipant.publishTrack(vTrack, {
                name: 'camera',
                source: Track.Source.Camera,
              });
              camPubRef.current = pub;
              if (!camOnRef.current) await pub.track?.mute().catch(() => {});
              console.log('[LiveKit] published camera', pub.trackSid);
            } catch (e) {
              console.warn('Не удалось опубликовать камеру в LiveKit:', e);
            }
          }
        } else if (camPubRef.current) {
          const pub = camPubRef.current;
          camPubRef.current = null;
          if (pub.track) {
            await room.localParticipant.unpublishTrack(pub.track).catch(() => {});
          }
        }

        // Микрофон
        const aTrack = audioStreamRef.current?.getAudioTracks()[0] ?? null;
        const curMicPub = micPubRef.current;

        if (aTrack && micState === 'ready') {
          if (curMicPub && curMicPub.track?.mediaStreamTrack !== aTrack) {
            micPubRef.current = null;
            if (curMicPub.track) {
              await room.localParticipant.unpublishTrack(curMicPub.track).catch(() => {});
            }
          }
          if (!micPubRef.current) {
            try {
              const pub = await room.localParticipant.publishTrack(aTrack, {
                name: 'microphone',
                source: Track.Source.Microphone,
              });
              micPubRef.current = pub;
              if (!micOnRef.current) await pub.track?.mute().catch(() => {});
              console.log('[LiveKit] published microphone', pub.trackSid);
            } catch (e) {
              console.warn('Не удалось опубликовать микрофон в LiveKit:', e);
            }
          }
        } else if (micPubRef.current) {
          const pub = micPubRef.current;
          micPubRef.current = null;
          if (pub.track) {
            await room.localParticipant.unpublishTrack(pub.track).catch(() => {});
          }
        }

        if (lkRoomRef.current === room && (camPubRef.current || micPubRef.current)) {
          console.log('[LiveKit] tracks published:', room.localParticipant.trackPublications.size);
        }
      })
      .catch((e) => {
        console.warn('Ошибка синхронизации треков LiveKit:', e);
      });
  };

  useEffect(() => {
    if (!joined || !lkRoom) return;
    requestMediaSync();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lkRoom, joined, videoStream, audioStream, camState, micState]);

  // Управление записью по кнопке
  const handleRecordClick = async () => {
    if (!isHost || recordBusy || recordState === 'finished') return;

    const pathParts = window.location.pathname.split('/').filter(Boolean);
    const linkToken = pathParts[pathParts.length - 1];
    const jwt = tokenStorage.get();
    if (!linkToken || !jwt) return;

    const apiBase = (import.meta.env.VITE_API_URL || 'http://localhost:8080').replace(/\/+$/, '');
    setRecordBusy(true);

    try {
      if (recordState === 'idle') {
        const res = await fetch(`${apiBase}/api/meetings/${linkToken}/record`, {
          method: 'POST',
          headers: { Authorization: `Bearer ${jwt}` },
        });
        console.log('[record] POST status:', res.status);
        if (res.ok || res.status === 409) {
          setRecordState('recording');
        } else {
          console.warn('Не удалось запустить запись:', res.status);
        }
      } else if (recordState === 'recording') {
        const res = await fetch(`${apiBase}/api/meetings/${linkToken}/record`, {
          method: 'DELETE',
          headers: { Authorization: `Bearer ${jwt}` },
        });
        console.log('[record] DELETE status:', res.status);
        if (res.ok || res.status === 409 || res.status === 404) {
          setRecordState('finished');
        } else {
          console.warn('Не удалось остановить запись:', res.status);
        }
      }
    } catch (e) {
      console.warn('Ошибка управления записью:', e);
    } finally {
      setRecordBusy(false);
    }
  };

  // Привязка локального screen stream к <video>
  useEffect(() => {
    if (screenVideoRef.current && screenStream) {
      screenVideoRef.current.srcObject = screenStream;
      screenVideoRef.current.play().catch(() => {});
    }
  }, [screenStream]);

  // Привязка удалённого screen stream к <video>
  useEffect(() => {
    if (remoteScreenVideoRef.current && remoteScreen) {
      remoteScreenVideoRef.current.srcObject = remoteScreen.stream;
      remoteScreenVideoRef.current.play().catch(() => {});
    }
  }, [remoteScreen]);

  // Скролл чата вниз
  useEffect(() => {
    if (chatOpen) chatEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [chatMessages, chatOpen, chatTab]);

  /* ---------- Загрузка встречи и настроек ---------- */
  useEffect(() => {
    const pathParts = window.location.pathname.split('/').filter(Boolean);
    const linkToken = pathParts[pathParts.length - 1];
    const apiBase = (import.meta.env.VITE_API_URL || 'http://localhost:8080').replace(/\/+$/, '');
    const jwt = tokenStorage.get();

    if (window.location.pathname.startsWith('/meetings/') && linkToken && !jwt) {
      const returnTo = window.location.pathname + window.location.search;
      window.location.href = `/role?next=${encodeURIComponent(returnTo)}`;
      return;
    }

    setMeeting({
      id: linkToken || 'unknown',
      title: '',
      description: '',
      date: '',
      time: '',
      host: '',
      participants: 0,
      status: 'scheduled',
    });

    if (linkToken && jwt) {
      fetch(`${apiBase}/api/meetings/${linkToken}/materials`, {
        headers: { Authorization: `Bearer ${jwt}` },
      })
        .then((r) => (r.ok ? r.json() : null))
        .then((data) => {
          if (data?.title || data?.description) {
            setMeeting((prev) =>
              prev
                ? {
                    ...prev,
                    title: data.title || '',
                    description: data.description || '',
                  }
                : prev
            );
          }
        })
        .catch(() => {});

      fetch(`${apiBase}/api/me`, { headers: { Authorization: `Bearer ${jwt}` } })
        .then((r) => (r.ok ? r.json() : null))
        .then((data) => {
          const u = data?.user ?? data;
          if (u?.id) {
            setUser({
              id: u.id,
              displayName: u.displayName || u.display_name || u.name || 'Пользователь',
              role: u.role || 'member',
            });
          }
        })
        .catch(() => {});
    }

    try {
      const s = JSON.parse(localStorage.getItem(STORAGE_SETTINGS) || 'null');
      if (s) {
        if (typeof s.volume === 'number') setVolume(s.volume);
        if (typeof s.camOn === 'boolean') setCamOn(s.camOn);
        if (typeof s.micOn === 'boolean') setMicOn(s.micOn);
      }
    } catch { /* ignore */ }
  }, []);

  /* ---------- Устройства и Медиапотоки ---------- */
  const refreshDevices = async () => {
    try {
      const all = await navigator.mediaDevices.enumerateDevices();
      setCams(all.filter((d) => d.kind === 'videoinput'));
      setMics(all.filter((d) => d.kind === 'audioinput'));
      setSpeakers(all.filter((d) => d.kind === 'audiooutput'));
    } catch { /* ignore */ }
  };
  const requestVideo = async (deviceId?: string) => {
    setCamState('loading');
    videoStreamRef.current?.getTracks().forEach((t) => t.stop());
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        video: deviceId ? { deviceId: { exact: deviceId } } : { width: { ideal: 1280 }, height: { ideal: 720 } },
      });
      videoStreamRef.current = stream;
      setVideoStream(stream);
      setCamState('ready');
      refreshDevices();
    } catch (e) {
      setCamState(errToState(e));
    }
  };
  const requestAudio = async (deviceId?: string) => {
    setMicState('loading');
    audioStreamRef.current?.getTracks().forEach((t) => t.stop());
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: deviceId ? { deviceId: { exact: deviceId }, echoCancellation: true } : { echoCancellation: true },
      });
      audioStreamRef.current = stream;
      setAudioStream(stream);
      setMicState('ready');
      refreshDevices();
    } catch (e) {
      setMicState(errToState(e));
    }
  };
  useEffect(() => {
    videoStreamRef.current?.getVideoTracks().forEach((t) => { t.enabled = camOn; });
  }, [camOn, videoStream]);
  useEffect(() => {
    audioStreamRef.current?.getAudioTracks().forEach((t) => { t.enabled = micOn; });
  }, [micOn, audioStream]);

  useEffect(() => {
    requestVideo();
    requestAudio();
    return () => {
      videoStreamRef.current?.getTracks().forEach((t) => t.stop());
      audioStreamRef.current?.getTracks().forEach((t) => t.stop());
      if (wsRef.current) wsRef.current.close();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Привязка локальных видео (preview + room) к videoStream.
  useEffect(() => {
    [previewRef.current, roomVideoRef.current].forEach((el) => {
      if (!el) return;
      el.srcObject = videoStream;
      if (videoStream) el.play().catch(() => {});
    });
  }, [videoStream, joined, chatOpen, participantsOpen, camOn]);

  // Живой уровень микрофона
  useEffect(() => {
    if (!audioStream) { setLevel(0); return; }
    const Ctor = window.AudioContext || (window as any).webkitAudioContext;
    const ctx = new Ctor();
    const src = ctx.createMediaStreamSource(audioStream);
    const analyser = ctx.createAnalyser();
    analyser.fftSize = 1024;
    src.connect(analyser);
    const data = new Uint8Array(analyser.fftSize);
    let raf = 0;
    let last = 0;
    const loop = (t: number) => {
      analyser.getByteTimeDomainData(data);
      let sum = 0;
      for (let i = 0; i < data.length; i++) { const v = (data[i] - 128) / 128; sum += v * v; }
      const rms = Math.sqrt(sum / data.length);
      if (t - last > 80) {
        setLevel(micOnRef.current ? Math.min(1, rms * 7) : 0);
        last = t;
      }
      raf = requestAnimationFrame(loop);
    };
    raf = requestAnimationFrame(loop);
    return () => {
      cancelAnimationFrame(raf);
      src.disconnect();
      ctx.close().catch(() => {});
    };
  }, [audioStream]);

  // Авто-сброс micTest из done/error → idle
  useEffect(() => {
    if (micTest !== 'done' && micTest !== 'error') return;
    const id = window.setTimeout(() => setMicTest('idle'), 3000);
    return () => window.clearTimeout(id);
  }, [micTest]);

  // Очистка mic-теста при размонтировании
  useEffect(() => {
    return () => {
      if (micRecRef.current && micRecRef.current.state !== 'inactive') {
        try { micRecRef.current.stop(); } catch { /* ignore */ }
      }
      if (micTestAudioRef.current) {
        try { micTestAudioRef.current.pause(); } catch { /* ignore */ }
        micTestAudioRef.current = null;
      }
    };
  }, []);

  /* ---------- Проверка звука (Web Audio beep) ---------- */
  const playTest = async () => {
    if (testing) return;
    setTesting(true);
    try {
      const Ctor = window.AudioContext || (window as any).webkitAudioContext;
      if (!Ctor) {
        window.setTimeout(() => setTesting(false), 500);
        return;
      }
      const ctx = new Ctor();
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.type = 'sine';
      osc.frequency.value = 880;
      const v = Math.max(0, Math.min(1, volumeRef.current / 100));
      gain.gain.value = v * 0.3;
      osc.connect(gain);
      gain.connect(ctx.destination);
      osc.start();
      window.setTimeout(() => {
        try { osc.stop(); ctx.close().catch(() => {}); } catch { /* ignore */ }
        setTesting(false);
      }, 1000);
    } catch {
      setTesting(false);
    }
  };

  /* ---------- Проверка микрофона (запись 3с → воспроизведение) ---------- */
  const runMicTest = async () => {
    if (micTest === 'recording' || micTest === 'playing') return;
    if (typeof MediaRecorder === 'undefined') {
      setMicTest('error');
      return;
    }
    const stream = audioStreamRef.current;
    if (!stream) {
      setMicTest('error');
      return;
    }
    const track = stream.getAudioTracks()[0] ?? null;
    const wasEnabled = track?.enabled ?? true;
    if (track) track.enabled = true;

    try {
      const chunks: BlobPart[] = [];
      const rec = new MediaRecorder(stream);
      micRecRef.current = rec;

      rec.ondataavailable = (e) => {
        if (e.data.size > 0) chunks.push(e.data);
      };

      rec.onerror = () => {
        if (track) track.enabled = wasEnabled;
        setMicTest('error');
      };

      rec.onstop = () => {
        if (track) track.enabled = wasEnabled;
        try {
          const blob = new Blob(chunks, { type: rec.mimeType || 'audio/webm' });
          const url = URL.createObjectURL(blob);
          const audio = new Audio(url);
          audio.volume = Math.max(0, Math.min(1, volumeRef.current / 100));
          micTestAudioRef.current = audio;
          setMicTest('playing');

          const cleanup = () => {
            try { URL.revokeObjectURL(url); } catch { /* ignore */ }
            micTestAudioRef.current = null;
          };

          audio.onended = () => {
            cleanup();
            setMicTest('done');
          };
          audio.onerror = () => {
            cleanup();
            setMicTest('error');
          };
          audio.play().catch(() => {
            cleanup();
            setMicTest('error');
          });
        } catch {
          setMicTest('error');
        }
      };

      setMicTest('recording');
      rec.start();
      window.setTimeout(() => {
        if (rec.state !== 'inactive') {
          try { rec.stop(); } catch { /* ignore */ }
        }
      }, 3000);
    } catch {
      if (track) track.enabled = wasEnabled;
      setMicTest('error');
    }
  };

  /* ---------- Демонстрация экрана ---------- */
  const startScreenShare = async () => {
    if (!canShareScreen) return;
    if (screenStreamRef.current) return;
    try {
      const stream = await navigator.mediaDevices.getDisplayMedia({
        video: { frameRate: { ideal: 30 } } as MediaTrackConstraints,
        audio: false,
      });
      screenStreamRef.current = stream;
      setScreenStream(stream);
      setSharing(true);

      const track = stream.getVideoTracks()[0];
      track.onended = () => { void stopScreenShare(); };

      if (lkRoomRef.current) {
        try {
          const pub = await lkRoomRef.current.localParticipant.publishTrack(track, {
            name: 'screen',
            source: Track.Source.ScreenShare,
          });
          screenPubRef.current = pub;
        } catch (e) {
          console.warn('Не удалось опубликовать screen track в LiveKit:', e);
        }
      }
    } catch (e) {
      console.warn('Пользователь отменил демонстрацию или она недоступна:', e);
      setSharing(false);
    }
  };

  const stopScreenShare = async () => {
    if (screenPubRef.current && lkRoomRef.current) {
      const track = screenPubRef.current.track;
      screenPubRef.current = null;
      if (track) {
        try {
          await lkRoomRef.current.localParticipant.unpublishTrack(track);
        } catch { /* ignore */ }
      }
    }
    screenStreamRef.current?.getTracks().forEach((t) => t.stop());
    screenStreamRef.current = null;
    setScreenStream(null);
    setSharing(false);
  };

  const toggleScreenShare = () => {
    if (sharing) void stopScreenShare();
    else void startScreenShare();
  };

  // Реакция на сентинел «встреча завершена» от ведущего.
  // Хост игнорирует (он сам сейчас отправляет и идёт на /results);
  // гости отключаются и уходят на /role.
  const handleRemoteMeetingEnded = () => {
    if (isHostRef.current || isEndingRef.current) return;
    console.log('[ws] meeting ended by host');
    camPubRef.current = null;
    micPubRef.current = null;
    if (lkRoomRef.current) {
      const r = lkRoomRef.current;
      lkRoomRef.current = null;
      try { void r.disconnect(); } catch { /* ignore */ }
    }
    videoStreamRef.current?.getTracks().forEach((t) => t.stop());
    audioStreamRef.current?.getTracks().forEach((t) => t.stop());
    try { wsRef.current?.close(); } catch { /* ignore */ }
    window.location.href = '/role';
  };

  /* ---------- ПОДКЛЮЧЕНИЕ ---------- */
  const handleJoin = () => {
    if (joining || joined) return;

    const pathParts = window.location.pathname.split('/').filter(Boolean);
    const linkToken = pathParts[pathParts.length - 1];
    const jwt = tokenStorage.get();

    if (!linkToken) return;
    if (!jwt) {
      const returnTo = window.location.pathname + window.location.search;
      window.location.href = `/role?next=${encodeURIComponent(returnTo)}`;
      return;
    }

    setJoining(true);
    localStorage.setItem(
      STORAGE_SETTINGS,
      JSON.stringify({ camOn, micOn, volume, camId, micId, speakerId }),
    );

    setJoined(true);
    setChatOpen(true);
    setJoining(false);
    setElapsed(0);

    const apiBase = (import.meta.env.VITE_API_URL || 'http://localhost:8080').replace(/\/+$/, '');
    const wsProtocol = apiBase.startsWith('https') ? 'wss:' : 'ws:';
    const wsHost = apiBase.replace(/^https?:\/\//, '');
    const wsUrl = `${wsProtocol}//${wsHost}/api/meetings/${linkToken}/ws?token=${jwt}`;
    try {
      const ws = new WebSocket(wsUrl);
      wsRef.current = ws;

      ws.onopen = () => {
        // media_state бэкенд не поддерживает, не шлём
      };

      ws.onclose = (e) => {
        console.warn('WS closed', e.code, e.reason);
        if (e.code === 4001) {
          alert('Вы были отключены от встречи из-за неактивности');
          videoStreamRef.current?.getTracks().forEach((t) => t.stop());
          audioStreamRef.current?.getTracks().forEach((t) => t.stop());
          window.location.href = '/dashboard';
        }
      };

      ws.onmessage = (event) => {
        let data: any;
        try {
          data = JSON.parse(event.data);
        } catch (e) {
          console.error('Ошибка парсинга WS', e);
          return;
        }
        if (!data || typeof data !== 'object') return;

        switch (data.type) {
          case 'history': {
            const ch = data.channel as 'chat' | 'questions';
            const raw: ChatMessage[] = Array.isArray(data.messages) ? data.messages : [];
            // Сентинел не показываем в чате, даже если он остался в истории из БД
            const filtered = raw.filter((m) => m.text !== MEETING_ENDED_SENTINEL);
            setChatMessages((prev) => [...prev.filter((m) => m.channel !== ch), ...filtered]);
            break;
          }
          case 'message': {
            if (data.message) {
              if (data.message.text === MEETING_ENDED_SENTINEL) {
                // Сигнал «встреча завершена» от ведущего. В чат не добавляем.
                handleRemoteMeetingEnded();
              } else {
                setChatMessages((prev) => [...prev, data.message]);
              }
            }
            break;
          }
          case 'participants': {
            setRawParticipants(Array.isArray(data.participants) ? data.participants : []);
            break;
          }
          case 'presence_check': {
            if (data.checkId && wsRef.current?.readyState === WebSocket.OPEN) {
              wsRef.current.send(JSON.stringify({ type: 'presence_confirm', checkId: data.checkId }));
            }
            break;
          }
          case 'meeting_ended': {
            // На случай, если бэк когда-нибудь добавит прямой тип
            handleRemoteMeetingEnded();
            break;
          }
          case 'error': {
            console.warn('WS error:', data.error, data.channel ?? '');
            break;
          }
        }
      };
      ws.onerror = () => {
        console.warn('WebSocket недоступен — работаем без реального чата');
      };
    } catch (error) {
      console.warn('WebSocket недоступен', error);
    }
  };

  // Подключение к LiveKit после входа в комнату
  useEffect(() => {
    if (!joined) return;
    const pathParts = window.location.pathname.split('/').filter(Boolean);
    const linkToken = pathParts[pathParts.length - 1];
    const jwt = tokenStorage.get();
    if (!linkToken || !jwt) return;

    let cancelled = false;
    const apiBase = (import.meta.env.VITE_API_URL || 'http://localhost:8080').replace(/\/+$/, '');

    (async () => {
      try {
        const res = await fetch(`${apiBase}/api/meetings/${linkToken}/video-token`, {
          headers: { Authorization: `Bearer ${jwt}` },
        });
        if (!res.ok) {
          console.warn('LiveKit: video-token недоступен', res.status);
          return;
        }
        const data = await res.json();
        if (!data?.token || !data?.serverURL) return;
        if (typeof data.canShareScreen === 'boolean') setTokenCanShare(data.canShareScreen);

        if (cancelled) return;

        const room = new Room({
          adaptiveStream: true,
          dynacast: true,
          audioCaptureDefaults: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
        });

        const addRemoteTrack = (
          track: RemoteTrack,
          pub: RemoteTrackPublication,
          participant: RemoteParticipant,
        ) => {
          if (pub.source === Track.Source.ScreenShare && track.kind === Track.Kind.Video) {
            const stream = new MediaStream([track.mediaStreamTrack]);
            setRemoteScreen({
              stream,
              participantId: participant.identity,
              participantName: participant.name || participant.identity,
            });
            return;
          }

          let kind: 'cam' | 'mic' | null = null;
          if (track.kind === Track.Kind.Audio) kind = 'mic';
          else if (track.kind === Track.Kind.Video && pub.source === Track.Source.Camera) kind = 'cam';

          if (!kind) return;

          setRemoteMedia((current) => {
            if (current.some((item) => item.sid === pub.trackSid)) return current;
            return [...current, {
              sid: pub.trackSid,
              track,
              participantId: participant.identity,
              participantName: participant.name || participant.identity,
              kind,
              muted: pub.isMuted,
            }];
          });
        };

        room.on(RoomEvent.TrackSubscribed, addRemoteTrack);

        room.on(RoomEvent.TrackUnsubscribed, (track: RemoteTrack, pub: RemoteTrackPublication) => {
          if (pub.source === Track.Source.ScreenShare) {
            setRemoteScreen((current) => current?.stream.getTracks().some(
              (mediaTrack) => mediaTrack.id === track.mediaStreamTrack.id,
            ) ? null : current);
            return;
          }
          setRemoteMedia((current) => current.filter((item) => item.sid !== pub.trackSid));
        });

        room.on(RoomEvent.TrackMuted, (pub: TrackPublication) => {
          setRemoteMedia((current) =>
            current.map((item) => item.sid === pub.trackSid ? { ...item, muted: true } : item),
          );
        });

        room.on(RoomEvent.TrackUnmuted, (pub: TrackPublication) => {
          setRemoteMedia((current) =>
            current.map((item) => item.sid === pub.trackSid ? { ...item, muted: false } : item),
          );
        });

        room.on(RoomEvent.ParticipantDisconnected, (participant: RemoteParticipant) => {
          setRemoteMedia((current) => current.filter((item) => item.participantId !== participant.identity));
          setRemoteScreen((current) => current?.participantId === participant.identity ? null : current);
        });

        await room.connect(data.serverURL, data.token);
        try { await room.startAudio(); } catch { /* ignore */ }
        if (cancelled) { await room.disconnect(); return; }

        room.remoteParticipants.forEach((participant) => {
          participant.trackPublications.forEach((publication) => {
            if (publication.isSubscribed && publication.track) {
              addRemoteTrack(publication.track, publication, participant);
            }
          });
        });

        lkRoomRef.current = room;
        setLkRoom(room);
      } catch (e) {
        console.warn('LiveKit не подключён:', e);
      }
    })();

    return () => {
      cancelled = true;
      camPubRef.current = null;
      micPubRef.current = null;
      screenPubRef.current = null;
      setRemoteMedia([]);
      setRemoteScreen(null);
      if (lkRoomRef.current) {
        const r = lkRoomRef.current;
        lkRoomRef.current = null;
        setLkRoom(null);
        try { void r.disconnect(); } catch { /* ignore */ }
      }
    };
  }, [joined]);

  const sendMessage = () => {
    const text = chatInput.trim();
    if (!text) return;
    // Защита: пользователь случайно не отправит «магическую» строку вручную
    if (text === MEETING_ENDED_SENTINEL) {
      setChatInput('');
      return;
    }
    if (!wsRef.current || wsRef.current.readyState !== WebSocket.OPEN) {
      console.warn('WebSocket не подключён — сообщение не отправлено');
      return;
    }
    wsRef.current.send(JSON.stringify({ type: 'message', channel: chatTab, text }));
    setChatInput('');
  };

  useEffect(() => {
    if (!joined) return;
    const started = Date.now();
    const id = window.setInterval(() => setElapsed(Math.floor((Date.now() - started) / 1000)), 1000);
    return () => window.clearInterval(id);
  }, [joined]);

  // Очистка при размонтировании
  useEffect(() => {
    return () => {
      screenStreamRef.current?.getTracks().forEach((t) => t.stop());
      setRemoteMedia([]);
      setRemoteScreen(null);
      if (lkRoomRef.current) {
        const r = lkRoomRef.current;
        lkRoomRef.current = null;
        try { void r.disconnect(); } catch { /* ignore */ }
      }
    };
  }, []);

  const leaveMeeting = async () => {
    await stopScreenShare();

    const pathParts = window.location.pathname.split('/').filter(Boolean);
    const linkToken = pathParts[pathParts.length - 1];
    const jwt = tokenStorage.get();
    const apiBase = (import.meta.env.VITE_API_URL || 'http://localhost:8080').replace(/\/+$/, '');

    if (isHost) {
      // === Ведущий завершает встречу ===
      // Защита от гонки: свой же сентинел вернётся через broadcast — не уходим на /role
      isEndingRef.current = true;

      // 1. Распространяем сигнал «встреча завершена» через чат-канал WS.
      //    Backend сохранит и разошлёт всем в комнате. Гости в onmessage
      //    вызовут handleRemoteMeetingEnded() и уйдут на /role.
      try {
        if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
          wsRef.current.send(JSON.stringify({
            type: 'message',
            channel: 'chat',
            text: MEETING_ENDED_SENTINEL,
          }));
          console.log('[ws] sent meeting-ended sentinel');
        }
      } catch { /* ignore */ }

      // 2. Даём backend разослать сентинел гостям (broadcast ~мгновенный)
      await new Promise((resolve) => setTimeout(resolve, 400));

      // 3. Останавливаем запись, если активна
      let stoppedNow = false;
      if (linkToken && jwt && recordState === 'recording') {
        try {
          const res = await fetch(`${apiBase}/api/meetings/${linkToken}/record`, {
            method: 'DELETE',
            headers: { Authorization: `Bearer ${jwt}` },
          });
          console.log('[record] DELETE status (leave):', res.status);
          stoppedNow = true;
        } catch { /* ignore */ }
      }

      // 4. Даём Egress время завершить файл до закрытия комнаты
      if (stoppedNow) {
        await new Promise((resolve) => setTimeout(resolve, 1500));
      }

      camPubRef.current = null;
      micPubRef.current = null;

      if (lkRoomRef.current) {
        const r = lkRoomRef.current;
        lkRoomRef.current = null;
        try { await r.disconnect(); } catch { /* ignore */ }
      }

      videoStreamRef.current?.getTracks().forEach((t) => t.stop());
      audioStreamRef.current?.getTracks().forEach((t) => t.stop());
      if (wsRef.current) wsRef.current.close();

      if (linkToken) {
        window.location.href = `/meetings/${linkToken}/results`;
      } else {
        window.location.href = '/dashboard';
      }
      return;
    }

    // === Гость сам выходит ===
    camPubRef.current = null;
    micPubRef.current = null;

    if (lkRoomRef.current) {
      const r = lkRoomRef.current;
      lkRoomRef.current = null;
      try { await r.disconnect(); } catch { /* ignore */ }
    }

    videoStreamRef.current?.getTracks().forEach((t) => t.stop());
    audioStreamRef.current?.getTracks().forEach((t) => t.stop());
    if (wsRef.current) wsRef.current.close();

    window.location.href = '/role';
  };

  const fmt = (s: number) => {
    const h = Math.floor(s / 3600);
    const m = String(Math.floor((s % 3600) / 60)).padStart(2, '0');
    const sec = String(s % 60).padStart(2, '0');
    return `${String(h).padStart(2, '0')}:${m}:${sec}`;
  };

  const camReady = camState === 'ready';
  const micReady = micState === 'ready';

  const recordLabel =
    recordState === 'idle'
      ? 'Начать запись'
      : recordState === 'recording'
        ? 'Идет запись'
        : 'Запись закончена';

  const brandIcon = (
    <svg className="dash-brand-icon" width="44" height="44" viewBox="0 0 44 44" fill="none" xmlns="http://www.w3.org/2000/svg">
      <path d="M8 0C5.87827 0 3.84344 0.842855 2.34315 2.34315C0.842855 3.84344 0 5.87827 0 8V36C0 38.1217 0.842855 40.1566 2.34315 41.6569C3.84344 43.1571 5.87827 44 8 44H36C38.1217 44 40.1566 43.1571 41.6569 41.6569C43.1571 40.1566 44 38.1217 44 36V8C44 5.87827 43.1571 3.84344 41.6569 2.34315C40.1566 0.842855 38.1217 0 36 0H8ZM7 15.522C7 14.392 7.916 13.478 9.046 13.478H24.046C25.3116 13.478 26.5254 13.9808 27.4203 14.8757C28.3152 15.7706 28.818 16.9844 28.818 18.25V28.478C28.818 29.606 27.902 30.522 26.772 30.522H11.772C10.5064 30.522 9.29261 30.0192 8.39769 29.1243C7.50276 28.2294 7 27.0156 7 25.75V15.522ZM35.364 14.022C35.516 13.9078 35.6968 13.8382 35.8862 13.8211C36.0756 13.804 36.266 13.8401 36.436 13.9253C36.6059 14.0105 36.7488 14.1415 36.8484 14.3034C36.9481 14.4653 37.0006 14.6519 37 14.842V29.158C37.0006 29.3481 36.9481 29.5347 36.8484 29.6966C36.7488 29.8585 36.6059 29.9895 36.436 30.0747C36.266 30.1599 36.0756 30.196 35.8862 30.1789C35.6968 30.1618 35.516 30.0922 35.364 29.978L31 26.702C30.7454 26.512 30.5386 26.2651 30.3963 25.9811C30.2539 25.6971 30.1798 25.3837 30.18 25.066V18.93C30.18 18.286 30.484 17.68 31 17.294L35.364 14.022Z" fillRule="evenodd" clipRule="evenodd" fill="#3474EC" />
    </svg>
  );

  /* ================= КОМНАТА ВСТРЕЧИ ================= */
  if (joined) {
    const filteredMessages = chatMessages.filter((m) => m.channel === chatTab);
    const filteredParticipants = participants.filter((p) =>
      p.name.toLowerCase().includes(searchQuery.toLowerCase())
    );

    const otherParticipants = participants.filter((p) => p.id !== user.id);
    const hostParticipants = filteredParticipants.filter((p) => p.isHost && p.id !== user.id);
    const selfParticipants = filteredParticipants.filter((p) => p.id === user.id);
    const memberParticipants = filteredParticipants.filter((p) => !p.isHost && p.id !== user.id);

    return (
      <div className="room-page">
        <header className="room-header">
          <div className="room-header-left">
            <div className="room-brand">
              {brandIcon}
              <span className="room-brand-text">Цифровые дни</span>
            </div>
            <div className="room-header-divider" />
            <h1 className="room-title" title={meeting?.title || meeting?.description || 'Встреча'}>
              {meeting?.title || meeting?.description || 'Встреча'}
            </h1>
          </div>
          <div className="room-header-right">
            {isHost && (
              <button
                type="button"
                className={`room-record-btn ${recordState}`}
                onClick={() => { void handleRecordClick(); }}
                disabled={recordBusy || recordState === 'finished'}
                title={
                  recordState === 'idle'
                    ? 'Начать запись встречи'
                    : recordState === 'recording'
                      ? 'Остановить запись'
                      : 'Запись завершена'
                }
              >
                <span className="room-rec-dot" />
                <span>{recordLabel}</span>
              </button>
            )}
            <div className="room-timer">
              <span className="room-timer-dot" />
              {fmt(elapsed)}
            </div>
          </div>
        </header>

        <main className="room-main">
          <div aria-hidden="true" style={{ display: 'none' }}>
            {remoteMedia
              .filter((item) => item.kind === 'mic' && !item.muted)
              .map((item) => (
                <RemoteAudio
                  key={item.sid}
                  track={item.track}
                  muted={!soundOn}
                  volume={volume}
                />
              ))}
          </div>
          {chatOpen && (
            <aside className="room-sidebar">
              <div className="room-sidebar-header">
                <h3 className="room-sidebar-title">
                  {chatTab === 'chat' ? <MessageSquare size={20} /> : <HelpCircle size={20} />}
                  <span className="room-sidebar-label">{chatTab === 'chat' ? 'Чат встречи' : 'Вопросы'}</span>
                </h3>
                <button className="room-sidebar-close" onClick={() => setChatOpen(false)}>
                  <X size={20} />
                </button>
              </div>
              <div className="room-chat-tabs">
                <button
                  className={`room-chat-tab ${chatTab === 'chat' ? 'active' : ''}`}
                  onClick={() => setChatTab('chat')}
                >
                  <MessageSquare size={16} /><span className="room-tab-label">Чат</span>
                </button>
                <button
                  className={`room-chat-tab ${chatTab === 'questions' ? 'active' : ''}`}
                  onClick={() => setChatTab('questions')}
                >
                  <HelpCircle size={16} /><span className="room-tab-label">Вопросы</span>
                </button>
              </div>
              <div className="room-chat-messages">
                {filteredMessages.length === 0 ? (
                  <p style={{ color: '#98A2B3', textAlign: 'center', marginTop: 20 }}>
                    {chatTab === 'chat' ? 'Нет сообщений' : 'Нет вопросов'}
                  </p>
                ) : (
                  filteredMessages.map((m, i) => (
                    <div key={m.id || i} className={`room-chat-msg ${m.author?.id === user.id ? 'own' : ''}`}>
                      <div className="room-chat-msg-header">
                        {m.author?.id === hostId ? (
                          <span className="room-chat-avatar host"><Crown size={13} /></span>
                        ) : (
                          <span className={`room-chat-avatar ${m.author?.id === user.id ? 'you' : ''}`}>
                            {(m.author?.displayName || 'П').charAt(0)}
                          </span>
                        )}
                        <span className="room-chat-author">{m.author?.displayName || 'Пользователь'}</span>
                        <span className="room-chat-time">
                          {m.createdAt ? new Date(m.createdAt).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' }) : ''}
                        </span>
                      </div>
                      <div className="room-chat-msg-text">{m.text}</div>
                    </div>
                  ))
                )}
                <div ref={chatEndRef} />
              </div>
              <div className="room-chat-input-row">
                <button className="room-chat-attach"><Paperclip size={20} /></button>
                <input
                  type="text"
                  placeholder={chatTab === 'chat' ? 'Введите сообщение...' : 'Задайте вопрос...'}
                  value={chatInput}
                  onChange={(e) => setChatInput(e.target.value)}
                  onKeyDown={(e) => e.key === 'Enter' && sendMessage()}
                  maxLength={2000}
                  className="room-chat-input"
                />
                <button className="room-chat-send" onClick={sendMessage}>
                  <Send size={20} />
                </button>
              </div>
            </aside>
          )}

          <div className="room-video-area">
            <div className="room-screen-share">
              {screenStream ? (
                <video
                  ref={screenVideoRef}
                  autoPlay
                  playsInline
                  muted
                  style={{ width: '100%', height: '100%', objectFit: 'contain', borderRadius: 12, background: '#000' }}
                />
              ) : remoteScreen ? (
                <>
                  <video
                    ref={remoteScreenVideoRef}
                    autoPlay
                    playsInline
                    style={{ width: '100%', height: '100%', objectFit: 'contain', borderRadius: 12, background: '#000' }}
                  />
                  <p className="room-screen-sub" style={{ position: 'absolute', bottom: 16, left: 16, margin: 0, padding: '4px 12px', background: 'rgba(0,0,0,0.6)', borderRadius: 8, color: '#fff' }}>
                    Экран: {remoteScreen.participantName}
                  </p>
                </>
              ) : (
                <>
                  <Monitor size={80} className="room-screen-icon" />
                  <h2 className="room-screen-title">Демонстрация экрана</h2>
                  <p className="room-screen-sub">
                    {canShareScreen
                      ? 'Нажмите кнопку «Монитор» внизу, чтобы начать демонстрацию'
                      : 'Экран может демонстрировать только ведущий'}
                  </p>
                </>
              )}
            </div>

            <div className="room-participants-grid">
              <div className="room-participant-tile active">
                {camReady && camOn ? (
                  <video ref={roomVideoRef} autoPlay playsInline muted className="room-tile-video" />
                ) : (
                  <UserRound size={48} className="room-tile-user-icon" />
                )}
                <div className={`room-tile-badge ${micOn && micReady ? '' : 'muted'}`}>
                  {micOn && micReady ? <Mic size={14} /> : <MicOff size={14} />}
                </div>
              </div>
              {otherParticipants.slice(0, 2).map((p) => {
                const participantVideo = remoteMedia.find(
                  (item) => item.participantId === p.id && item.kind === 'cam' && !item.muted,
                );
                return (
                  <div key={p.id} className="room-participant-tile">
                    {participantVideo ? (
                      <RemoteVideo track={participantVideo.track} className="room-tile-video" />
                    ) : (
                      <UserRound size={48} className="room-tile-user-icon" />
                    )}
                    <div className={`room-tile-badge ${p.micOn ? '' : 'muted'}`}>
                      {p.micOn ? <Mic size={14} /> : <MicOff size={14} />}
                    </div>
                  </div>
                );
              })}
              {otherParticipants.length > 2 && (
                <div className="room-participant-tile counter">
                  <span>+{otherParticipants.length - 2}</span>
                </div>
              )}
            </div>
          </div>

          {participantsOpen && (
            <aside className="room-sidebar">
              <div className="room-sidebar-header">
                <h3 className="room-sidebar-title">
                  <Users size={20} />
                  <span className="room-sidebar-label">Участники</span>
                  <span className="room-sidebar-count">({participants.length})</span>
                </h3>
                <button className="room-sidebar-close" onClick={() => setParticipantsOpen(false)}>
                  <X size={20} />
                </button>
              </div>
              <div className="room-participants-search">
                <Search size={18} className="search-icon" />
                <input
                  type="text"
                  placeholder="Поиск участников..."
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                />
              </div>
              <div className="room-participants-list">
                {participants.length === 0 ? (
                  <p style={{ color: '#98A2B3', textAlign: 'center', marginTop: 20 }}>
                    Пока нет участников
                  </p>
                ) : (
                  <>
                    {hostParticipants.length > 0 && (
                      <>
                        <div className="room-group-title">Ведущий</div>
                        {hostParticipants.map((p) => (
                          <div key={p.id} className="room-user-row">
                            <Crown size={16} className="room-user-crown" />
                            <span className="room-user-name">{p.name}</span>
                            {p.micOn ? <Mic size={16} className="room-user-mic" /> : <MicOff size={16} className="room-user-mic muted" />}
                          </div>
                        ))}
                      </>
                    )}
                    {selfParticipants.length > 0 && (
                      <>
                        <div className="room-group-title">Вы</div>
                        {selfParticipants.map((p) => (
                          <div key={p.id} className="room-user-row">
                            {p.isHost ? (
                              <Crown size={16} className="room-user-crown" />
                            ) : (
                              <UserRound size={16} className="room-user-icon" />
                            )}
                            <span className="room-user-name">{p.name}</span>
                            {p.micOn ? <Mic size={16} className="room-user-mic" /> : <MicOff size={16} className="room-user-mic muted" />}
                          </div>
                        ))}
                      </>
                    )}
                    {memberParticipants.length > 0 && (
                      <>
                        <div className="room-group-title">Участники</div>
                        {memberParticipants.map((p) => (
                          <div key={p.id} className="room-user-row">
                            <UserRound size={16} className="room-user-icon" />
                            <span className="room-user-name">{p.name}</span>
                            {p.micOn ? <Mic size={16} className="room-user-mic" /> : <MicOff size={16} className="room-user-mic muted" />}
                          </div>
                        ))}
                      </>
                    )}
                  </>
                )}
              </div>
            </aside>
          )}
        </main>

        <footer className="room-controls-panel">
          <div className="room-controls-inner">
            <button
              className={`room-btn ${chatOpen ? 'active' : ''}`}
              title="Чат"
              onClick={() => setChatOpen((v) => !v)}
            >
              <MessageSquare size={34} strokeWidth={1.5} />
            </button>
            <span className="room-divider" />
            <button className={`room-btn ${!soundOn ? 'danger' : ''}`} title="Звук" onClick={() => setSoundOn((v) => !v)}>
              <Headphones size={34} strokeWidth={1.5} />
            </button>
            <span className="room-divider" />
            <button className={`room-btn ${!micOn ? 'danger' : ''}`} title="Микрофон" onClick={() => setMicOn(!micOn)}>
              {micOn ? <Mic size={34} strokeWidth={1.5} /> : <MicOff size={34} strokeWidth={1.5} />}
            </button>
            <span className="room-divider" />
            <button className={`room-btn ${!camOn ? 'danger' : ''}`} title="Камера" onClick={() => setCamOn(!camOn)}>
              {camOn ? <Video size={34} strokeWidth={1.5} /> : <VideoOff size={34} strokeWidth={1.5} />}
            </button>
            <span className="room-divider" />
            <button
              className={`room-btn ${sharing ? 'active' : ''}`}
              title={canShareScreen ? (sharing ? 'Остановить демонстрацию' : 'Демонстрация экрана') : 'Только ведущий может демонстрировать экран'}
              disabled={!canShareScreen}
              onClick={toggleScreenShare}
            >
              <Monitor size={34} strokeWidth={1.5} />
            </button>
            <span className="room-divider" />
            <button
              className={`room-btn ${participantsOpen ? 'active' : ''}`}
              title="Участники"
              onClick={() => setParticipantsOpen((v) => !v)}
            >
              <Users size={34} strokeWidth={1.5} />
            </button>
            <span className="room-divider" />
            <button className="room-btn-end" title="Завершить встречу" onClick={() => { void leaveMeeting(); }}>
              <Phone size={32} strokeWidth={2} style={{ transform: 'rotate(135deg)' }} />
            </button>
          </div>
        </footer>
      </div>
    );
  }

  /* ================= ПРОВЕРКА ОБОРУДОВАНИЯ ================= */
  return (
    <div className="dash-page">
      <header className="dash-header">
        <div className="dash-brand">
          {brandIcon}
          <span className="dash-brand-text">Цифровые дни</span>
        </div>
        <div className="dash-user" onClick={() => { tokenStorage.clear(); window.location.href = '/role'; }} title="Выйти">
          <div className="dash-avatar">{user.displayName.charAt(0).toUpperCase()}</div>
        </div>
      </header>

      <main className="dash-content join-content">
        <div className="create-top">
          <button className="back-link" onClick={() => window.location.href = '/dashboard'}>
            <ChevronLeft size={20} />
            <span>Вернуться назад</span>
          </button>
          <h1 className="create-title">Проверка оборудования</h1>
          <p className="create-subtitle">Настройте звук и видео перед подключением</p>
        </div>

        <div className="join-card">
          <div className="join-col join-camera">
            <h2 className="join-camera-title">Камера</h2>
            <div className="join-preview join-camera-preview">
              {camReady && camOn ? (
                <video ref={previewRef} autoPlay playsInline muted className="join-video" />
              ) : (
                <div className="join-preview-center">
                  <UserRound size={120} strokeWidth={1.2} className="join-preview-glyph" />
                </div>
              )}
              {(!camOn || !camReady) && (
                <div className="join-cam-badge">
                  <VideoOff size={22} />
                </div>
              )}
            </div>
            <div className="join-camera-row">
              <span className="join-camera-label">Камера</span>
              <DeviceSelect
                value={camId}
                devices={cams}
                fallback="Встроенная камера"
                onChange={(id) => { setCamId(id); requestVideo(id || undefined); }}
              />
            </div>
            <div className="join-camera-row join-camera-toggle">
              <span className="join-camera-label">Камера включена</span>
              <Toggle
                checked={camOn && camReady}
                disabled={camState === 'loading'}
                label="Камера"
                onChange={(v) => (camReady ? setCamOn(v) : v && requestVideo(camId || undefined))}
              />
            </div>
          </div>

          <div className="join-divider" aria-hidden="true" />

          <div className="join-col join-sound">
            <h2 className="join-sound-title">Звук</h2>
            <h3 className="join-sound-subtitle">Микрофон</h3>
            <DeviceSelect
              value={micId}
              devices={mics}
              fallback="Встроенный микрофон"
              onChange={(id) => { setMicId(id); requestAudio(id || undefined); }}
            />
            <div className="join-sound-row">
              <LevelMeter level={level} active={micTest === 'recording'} />
              <button
                type="button"
                className={`join-outline-btn ${micTest === 'recording' ? 'recording' : ''} ${micTest === 'done' ? 'success' : ''}`}
                onClick={() => { void runMicTest(); }}
                disabled={micTest === 'recording' || micTest === 'playing' || !micReady}
              >
                <Mic size={18} />
                <span>Проверить микрофон</span>
              </button>
            </div>
            <div className="join-sound-divider" aria-hidden="true" />
            <h3 className="join-sound-subtitle">Наушники и динамики</h3>
            <DeviceSelect
              value={speakerId}
              devices={speakers}
              fallback="Динамики по умолчанию"
              disabled={!sinkSupported}
              onChange={setSpeakerId}
            />
            <div className="join-sound-row join-sound-volume">
              <Volume2 size={22} className="join-volume-icon" />
              <input
                id="join-volume"
                type="range"
                min={0}
                max={100}
                value={volume}
                className="join-range"
                style={{ background: `linear-gradient(90deg, #3474EC ${volume}%, #E5E7EB ${volume}%)` }}
                onChange={(e) => setVolume(Number(e.target.value))}
              />
              <span className="join-volume-value">{volume}%</span>
              <button type="button" className="join-outline-btn" onClick={playTest} disabled={testing}>
                <Volume2 size={18} />
                <span>Проверить звук</span>
              </button>
            </div>
          </div>
        </div>

        <div className="join-footer">
          <div className="join-info-banner">
            <Info size={24} className="join-info-icon" />
            <p>Убедитесь, что устройства выбраны правильно. Вы сможете изменить настройки во время встречи.</p>
          </div>
          <div className="join-actions">
            <button type="button" className="dash-btn-primary" onClick={handleJoin} disabled={joining}>
              {joining ? <span className="loader small" /> : <LogIn size={22} />}
              <span>{joining ? 'Подключение…' : 'Подключиться к встрече'}</span>
            </button>
          </div>
        </div>
      </main>
    </div>
  );
}

export default JoinMeeting;