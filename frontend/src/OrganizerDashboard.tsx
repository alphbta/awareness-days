import { useEffect, useRef, useState } from 'react';
import { MoreHorizontal, Plus, Video, Trash2, Users } from 'lucide-react';
import { tokenStorage, authApi, meetingApi } from './api';
import type { User } from './types';

// Используем интерфейс, который возвращает бэкенд
interface Meeting {
  id: string;
  title: string;
  description: string;
  startsAt: string;
  createdAt: string;
  link: string;
  host: { id: string; displayName: string };
  // Локальные поля для UI (вычисляются на лету)
  parsedDate?: Date;
  status?: 'upcoming' | 'scheduled' | 'completed';
}

function OrganizerDashboard() {
  const [user, setUser] = useState<User | null>(null);
  const [meetings, setMeetings] = useState<Meeting[]>([]);
  const [activeTab, setActiveTab] = useState<'scheduled' | 'completed'>('scheduled');
  const [openMenuId, setOpenMenuId] = useState<string | null>(null);
  const menuRef = useRef<HTMLDivElement>(null);

  // Загружаем пользователя и встречи с бэкенда
  useEffect(() => {
    const fetchData = async () => {
      try {
        const currentUser = await authApi.me();

        // ПРОВЕРКА РОЛИ: если это не организатор — не пускаем сюда
        if (currentUser.role !== 'organizer') {
          alert('У вас нет прав для доступа к панели организатора.');
          window.location.href = '/';
          return;
        }

        setUser(currentUser);

        const meetingsData = await meetingApi.list();
        const now = Date.now();
        const DAY = 24 * 60 * 60 * 1000;

        const enrichedMeetings = meetingsData
          .map((m) => {
            const dt = new Date(m.startsAt);
            const diff = dt.getTime() - now;
            let status: 'upcoming' | 'scheduled' | 'completed' = 'scheduled';
            if (diff < 0) status = 'completed';
            else if (diff < DAY) status = 'upcoming';
            return { ...m, parsedDate: dt, status };
          })
          .sort((a, b) => (a.parsedDate?.getTime() || 0) - (b.parsedDate?.getTime() || 0));

        setMeetings(enrichedMeetings);
      } catch (err) {
        console.error('Ошибка загрузки:', err);
        const errorMessage = err instanceof Error ? err.message : String(err);
        const isAuthError =
          errorMessage.includes('Сессия завершена') ||
          errorMessage.includes('unauthorized') ||
          errorMessage.includes('Пользователь не найден');

        if (isAuthError) {
          tokenStorage.clear();
          window.location.href = '/login';
        } else {
          alert('Ошибка при загрузке данных с сервера: ' + errorMessage);
        }
      }
    };

    fetchData();
  }, []);

  // Закрытие меню удаления по клику вне его
  useEffect(() => {
    const handler = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setOpenMenuId(null);
      }
    };
    document.addEventListener('mousedown', handler);
    return () => document.removeEventListener('mousedown', handler);
  }, []);

  const logout = () => {
    tokenStorage.clear();
    window.location.href = '/role';
  };

  // Функция удаления. На бэкенде сейчас НЕТ такого эндпоинта.
  // Если бэкендер добавит DELETE /api/meetings/{id}, раскомментируйте код.
  const deleteMeeting = (id: string) => {
    // await meetingApi.delete(id);
    alert('Функция удаления пока не поддерживается сервером.');
    setOpenMenuId(null);
  };

  if (!user) {
    return (
      <main className="loading">
        <span className="loader" />
      </main>
    );
  }

  const upcomingMeeting = meetings.find((m) => m.status === 'upcoming');
  const scheduledMeetings = meetings.filter((m) => m.status === 'scheduled');
  const completedMeetings = meetings.filter((m) => m.status === 'completed');

  // Форматирование даты для красивого вывода
  const formatDate = (date?: Date) =>
    date ? date.toLocaleDateString('ru-RU', { day: 'numeric', month: 'long' }) : '';
  const formatTime = (date?: Date) =>
    date ? date.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' }) : '';

  // Ссылка для запуска встречи (берем path из полной ссылки бэкенда)
  const getJoinLink = (link: string) => {
    try {
      const url = new URL(link);
      return url.pathname; // вернет /meetings/abc123
    } catch {
      return `/meetings/${link.split('/').pop()}`;
    }
  };

  // Иконка-календарь из макета (23x23) — используется в карточке и списке
  const calendarSvg = (
    <svg width="23" height="23" viewBox="0 0 33 33" fill="none" xmlns="http://www.w3.org/2000/svg">
      <path d="M8.932 19.2417C9.47791 19.2417 10.0015 19.0249 10.3875 18.6389C10.7735 18.2528 10.9904 17.7293 10.9904 17.1834C10.9904 16.6375 10.7735 16.1139 10.3875 15.7279C10.0015 15.3419 9.47791 15.125 8.932 15.125C8.38609 15.125 7.86253 15.3419 7.47651 15.7279C7.09049 16.1139 6.87362 16.6375 6.87362 17.1834C6.87362 17.7293 7.09049 18.2528 7.47651 18.6389C7.86253 19.0249 8.38609 19.2417 8.932 19.2417ZM10.9917 24.0597C10.9917 24.6057 10.7749 25.1292 10.3889 25.5152C10.0028 25.9013 9.47929 26.1181 8.93337 26.1181C8.38746 26.1181 7.8639 25.9013 7.47788 25.5152C7.09186 25.1292 6.875 24.6057 6.875 24.0597C6.875 23.5138 7.09186 22.9903 7.47788 22.6043C7.8639 22.2182 8.38746 22.0014 8.93337 22.0014C9.47929 22.0014 10.0028 22.2182 10.3889 22.6043C10.7749 22.9903 10.9917 23.5138 10.9917 24.0597ZM16.5 19.2417C17.0459 19.2417 17.5695 19.0249 17.9555 18.6389C18.3415 18.2528 18.5584 17.7293 18.5584 17.1834C18.5584 16.6375 18.3415 16.1139 17.9555 15.7279C17.5695 15.3419 17.0459 15.125 16.5 15.125C15.9541 15.125 15.4305 15.3419 15.0445 15.7279C14.6585 16.1139 14.4416 16.6375 14.4416 17.1834C14.4416 17.7293 14.6585 18.2528 15.0445 18.6389C15.4305 19.0249 15.9541 19.2417 16.5 19.2417ZM18.5597 24.0597C18.5597 24.6057 18.3429 25.1292 17.9569 25.5152C17.5708 25.9013 17.0473 26.1181 16.5014 26.1181C15.9555 26.1181 15.4319 25.9013 15.0459 25.5152C14.6599 25.1292 14.443 24.6057 14.443 24.0597C14.443 23.5138 14.6599 22.9903 15.0459 22.6043C15.4319 22.2182 15.9555 22.0014 16.5014 22.0014C17.0473 22.0014 17.5708 22.2182 17.9569 22.6043C18.3429 22.9903 18.5597 23.5138 18.5597 24.0597ZM24.0597 19.2417C24.6057 19.2417 25.1292 19.0249 25.5152 18.6389C25.9013 18.2528 26.1181 17.7293 26.1181 17.1834C26.1181 16.6375 25.9013 16.1139 25.5152 15.7279C25.1292 15.3419 24.6057 15.125 24.0597 15.125C23.5138 15.125 22.9903 15.3419 22.6043 15.7279C22.2182 16.1139 22.0014 16.6375 22.0014 17.1834C22.0014 17.7293 22.2182 18.2528 22.6043 18.6389C22.9903 19.0249 23.5138 19.2417 24.0597 19.2417ZM33 6.875C33 5.05164 32.2757 3.30295 30.9864 2.01364C29.697 0.724328 27.9484 0 26.125 0H6.875C5.05164 0 3.30295 0.724328 2.01364 2.01364C0.724328 3.30295 0 5.05164 0 6.875V26.125C0 27.9484 0.724328 29.697 2.01364 30.9864C3.30295 32.2757 5.05164 33 6.875 33H26.125C27.9484 33 29.697 32.2757 30.9864 30.9864C32.2757 29.697 33 27.9484 33 26.125V6.875ZM2.75 11H30.25V26.125C30.25 27.219 29.8154 28.2682 29.0418 29.0418C28.2682 29.8154 27.219 30.25 26.125 30.25H6.875C5.78098 30.25 4.73177 29.8154 3.95818 29.0418C3.1846 28.2682 2.75 27.219 2.75 26.125V11ZM6.875 2.75H26.125C27.219 2.75 28.2682 3.1846 29.0418 3.95818C29.8154 4.73177 30.25 5.78098 30.25 6.875V8.25H2.75V6.875C2.75 5.78098 3.1846 4.73177 3.95818 3.95818C4.73177 3.1846 5.78098 2.75 6.875 2.75Z" fill="#3474EC" />
    </svg>
  );

  return (
    <div className="dash-page">
      {/* Шапка */}
      <header className="dash-header">
        <div className="dash-brand">
          <svg className="dash-brand-icon" width="44" height="44" viewBox="0 0 44 44" fill="none" xmlns="http://www.w3.org/2000/svg">
            <path d="M8 0C5.87827 0 3.84344 0.842855 2.34315 2.34315C0.842855 3.84344 0 5.87827 0 8V36C0 38.1217 0.842855 40.1566 2.34315 41.6569C3.84344 43.1571 5.87827 44 8 44H36C38.1217 44 40.1566 43.1571 41.6569 41.6569C43.1571 40.1566 44 38.1217 44 36V8C44 5.87827 43.1571 3.84344 41.6569 2.34315C40.1566 0.842855 38.1217 0 36 0H8ZM7 15.522C7 14.392 7.916 13.478 9.046 13.478H24.046C25.3116 13.478 26.5254 13.9808 27.4203 14.8757C28.3152 15.7706 28.818 16.9844 28.818 18.25V28.478C28.818 29.606 27.902 30.522 26.772 30.522H11.772C10.5064 30.522 9.29261 30.0192 8.39769 29.1243C7.50276 28.2294 7 27.0156 7 25.75V15.522ZM35.364 14.022C35.516 13.9078 35.6968 13.8382 35.8862 13.8211C36.0756 13.804 36.266 13.8401 36.436 13.9253C36.6059 14.0105 36.7488 14.1415 36.8484 14.3034C36.9481 14.4653 37.0006 14.6519 37 14.842V29.158C37.0006 29.3481 36.9481 29.5347 36.8484 29.6966C36.7488 29.8585 36.6059 29.9895 36.436 30.0747C36.266 30.1599 36.0756 30.196 35.8862 30.1789C35.6968 30.1618 35.516 30.0922 35.364 29.978L31 26.702C30.7454 26.512 30.5386 26.2651 30.3963 25.9811C30.2539 25.6971 30.1798 25.3837 30.18 25.066V18.93C30.18 18.286 30.484 17.68 31 17.294L35.364 14.022Z" fillRule="evenodd" clipRule="evenodd" fill="#3474EC" />
          </svg>
          <span className="dash-brand-text">Цифровые дни</span>
        </div>
        <div className="dash-user" onClick={logout} title="Выйти">
          <div className="dash-avatar">{user.displayName ? user.displayName.charAt(0).toUpperCase() : 'U'}</div>
        </div>
      </header>

      {/* Основной контент */}
      <main className="dash-content">
        {/* Ближайшие встречи */}
        <section className="dash-section">
          <div className="dash-section-header">
            <h1>Ближайшие встречи</h1>
            {/* Кнопка справа в шапке — только если есть ближайшая встреча (макет 1).
                В пустом состоянии (макет 2) кнопка в шапке скрыта,
                остаётся только центральная кнопка внутри заглушки */}
            {upcomingMeeting && (
              <button className="dash-btn-primary" onClick={() => (window.location.href = '/dashboard/create')}>
                <Plus size={18} />
                <span>Создать встречу</span>
              </button>
            )}
          </div>

          {upcomingMeeting ? (
            <div className="dash-upcoming-card">
              {/* Верхняя строка: иконка + заголовок/дата + бейдж (единственный) */}
              <div className="upcoming-row upcoming-row-top">
                <div className="upcoming-icon-wrap">{calendarSvg}</div>
                <div className="upcoming-info">
                  <h2 className="upcoming-title">{upcomingMeeting.title}</h2>
                  <p className="upcoming-datetime">
                    {formatDate(upcomingMeeting.parsedDate)} · {formatTime(upcomingMeeting.parsedDate)}
                  </p>
                </div>
                <span className="dash-badge dash-badge-green">Предстоящая</span>
              </div>

              {/* Нижняя строка: ведущий/участники + кнопка запуска */}
              <div className="upcoming-row upcoming-row-bottom">
                <div className="upcoming-meta-spacer" />
                <p className="upcoming-meta">
                  Ведущий: {upcomingMeeting.host.displayName} &nbsp;·&nbsp; Участники: 0
                </p>
                <button
                  className="dash-btn-primary dash-btn-launch"
                  onClick={() => {
                    // Бэкенд возвращает полную ссылку (http://.../meetings/xxx)
                    // Берем из нее только путь (/meetings/xxx)
                    window.location.href = getJoinLink(upcomingMeeting.link);
                  }}
                >
                  <Video size={18} fill="currentColor" />
                  <span>Запустить встречу</span>
                </button>
              </div>
            </div>
          ) : (
            <div className="dash-empty-box">
              <div className="dash-empty-icon">{calendarSvg}</div>
              <h2>Пока нет ближайших встреч</h2>
              <p>Создайте новую встречу, и она появится здесь</p>
              <button className="dash-btn-primary dash-btn-create" onClick={() => (window.location.href = '/dashboard/create')}>
                <Plus size={18} />
                <span>Создать встречу</span>
              </button>
            </div>
          )}
        </section>

        {/* Мои встречи */}
        <section className="dash-section">
          <h2 className="dash-subtitle">Мои встречи</h2>

          <div className="dash-tabs">
            <button
              className={`dash-tab ${activeTab === 'scheduled' ? 'active' : ''}`}
              onClick={() => setActiveTab('scheduled')}
            >
              Запланированные
            </button>
            <button
              className={`dash-tab ${activeTab === 'completed' ? 'active' : ''}`}
              onClick={() => setActiveTab('completed')}
            >
              Завершённые
            </button>
          </div>

          <div className="dash-list">
            {(activeTab === 'scheduled' ? scheduledMeetings : completedMeetings).length > 0 ? (
              (activeTab === 'scheduled' ? scheduledMeetings : completedMeetings).map((meeting) => (
                <div key={meeting.id} className="dash-list-item">
                  <div className="dash-list-item-left">
                    <div className="dash-list-icon">{calendarSvg}</div>
                    <span className="dash-list-date">
                      {formatDate(meeting.parsedDate)} · {formatTime(meeting.parsedDate)}
                    </span>
                    <span className="dash-list-title">{meeting.title}</span>
                  </div>
                  <div className="dash-list-item-right" ref={openMenuId === meeting.id ? menuRef : undefined}>
                    <div className="dash-list-participants">
                      <Users size={20} />
                      <span>0</span>
                    </div>
                    {/* Кнопку удаления скрываем, пока на бэкенде нет DELETE эндпоинта */}
                    {false && (
                      <button
                        className="dash-btn-icon"
                        onClick={(e) => {
                          e.stopPropagation();
                          setOpenMenuId(openMenuId === meeting.id ? null : meeting.id);
                        }}
                      >
                        <MoreHorizontal size={20} />
                      </button>
                    )}
                    {openMenuId === meeting.id && (
                      <div className="dash-menu">
                        <button className="dash-menu-item dash-menu-item-danger" onClick={() => deleteMeeting(meeting.id)}>
                          <Trash2 size={16} />
                          <span>Удалить</span>
                        </button>
                      </div>
                    )}
                  </div>
                </div>
              ))
            ) : (
              <div className="dash-empty-list">
                <p>{activeTab === 'scheduled' ? 'Пока нет запланированных встреч' : 'Пока нет завершённых встреч'}</p>
              </div>
            )}
          </div>
        </section>
      </main>
    </div>
  );
}

export default OrganizerDashboard;