export interface User {
  id: string;
  /** Для гостя — пустая строка (""), поле всё равно приходит в JSON */
  email: string;
  displayName: string;
  role: 'member' | 'organizer' | 'admin' | string;
  /** true, если вход по нику через /api/auth/guest (без аккаунта в БД) */
  guest?: boolean;
}

export interface AuthResponse {
  user: User;
  token: string;
}

export type AuthMode = 'login' | 'register';
export type RoleType = 'member' | 'organizer';