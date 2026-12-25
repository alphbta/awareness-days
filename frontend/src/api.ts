import type { AuthResponse, User } from './types';

const API_URL = (import.meta.env.VITE_API_URL ?? 'http://localhost:8080').replace(/\/$/, '');
const TOKEN_KEY = 'awareness-days-token';

interface ApiErrorBody {
  error?: string;
  message?: string;
}

export const tokenStorage = {
  get: () => localStorage.getItem(TOKEN_KEY) ?? sessionStorage.getItem(TOKEN_KEY),
  set: (token: string, remember = true) => {
    localStorage.removeItem(TOKEN_KEY);
    sessionStorage.removeItem(TOKEN_KEY);
    (remember ? localStorage : sessionStorage).setItem(TOKEN_KEY, token);
  },
  clear: () => {
    localStorage.removeItem(TOKEN_KEY);
    sessionStorage.removeItem(TOKEN_KEY);
  },
};

async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const token = tokenStorage.get();
  const response = await fetch(`${API_URL}${path}`, {
    ...options,
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...options.headers,
    },
  });

  const body = await response.json().catch(() => null);

  if (!response.ok) {
    const errorBody = body as ApiErrorBody | null;
    const message = errorBody?.error || errorBody?.message || 'Не удалось выполнить запрос. Попробуйте ещё раз.';
    throw new Error(translateError(message));
  }

  return body as T;
}

function translateError(message: string): string {
  const known: Record<string, string> = {
    'invalid email or password': 'Неверная почта или пароль.',
    'email already registered': 'Пользователь с такой почтой уже зарегистрирован.',
    'email, displayName and password (10+ chars) are required': 'Заполните все поля. Пароль должен содержать не менее 10 символов.',
    'displayName is required (1-40 characters, no control symbols)': 'Введите имя (1–40 символов, без управляющих и невидимых символов).',
    'unauthorized': 'Сессия завершена. Войдите снова.',
    'user not found': 'Пользователь не найден.',
    'only organizers can create meetings': 'Только организаторы могут создавать встречи.',
    'title is required': 'Введите название встречи.',
    'startsAt must be in the future': 'Дата и время встречи должны быть в будущем.',
    'host not found': 'Ведущий не найден.',
    'role is not assigned yet': 'Роль ещё не назначена. Обратитесь к администратору.',
    'registration required': 'Требуется регистрация.',
    'forbidden': 'Доступ запрещён.',
  };
  return known[message] ?? message;
}

// --- ТИПЫ ДЛЯ ВСТРЕЧ ---
export interface MeetingResponse {
  id: string;
  title: string;
  description: string;
  startsAt: string;
  createdAt: string;
  link: string;
  host: {
    id: string;
    displayName: string;
  };
}

export interface GuestAuthResponse {
  user: { id: string; displayName: string; role: string; guest?: boolean };
  token: string;
}

export const authApi = {
  login: (email: string, password: string) =>
    request<AuthResponse>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ email, password }),
    }),

  register: (email: string, password: string, displayName: string) =>
    request<AuthResponse>('/api/auth/register', {
      method: 'POST',
      body: JSON.stringify({ email, password, displayName }),
    }),

  // Вход гостя по нику: без регистрации и пароля, роль member на стороне бэкенда
  guestLogin: (displayName: string) =>
    request<GuestAuthResponse>('/api/auth/guest', {
      method: 'POST',
      body: JSON.stringify({ displayName }),
    }),

  me: () => request<User>('/api/me'),

  health: async () => {
    const response = await fetch(`${API_URL}/health`);
    return response.ok;
  },
};

// --- API ДЛЯ ВСТРЕЧ ---
export const meetingApi = {
  create: (data: { title: string; description: string; startsAt: string; hostId: string }) =>
    request<MeetingResponse>('/api/meetings', {
      method: 'POST',
      body: JSON.stringify(data),
    }),

  list: () => request<MeetingResponse[]>('/api/meetings'),
};

// --- API ДЛЯ ПОЛЬЗОВАТЕЛЕЙ ---
export interface UserResponse {
  id: string;
  displayName: string;
}

export const userApi = {
  list: () => request<UserResponse[]>('/api/users'),
};