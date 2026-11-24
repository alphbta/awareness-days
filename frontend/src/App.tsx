import LoginPage from './LoginPage';
import RoleSelect from './RoleSelect';
import OrganizerDashboard from './OrganizerDashboard';
import CreateMeeting from './CreateMeeting';
import JoinMeeting from './JoinMeeting';

function App() {
  const path = window.location.pathname;

  if (path === '/role') return <RoleSelect />;
  if (path === '/dashboard/create') return <CreateMeeting />;
  if (path === '/dashboard') return <OrganizerDashboard />;

  // Старый вариант (для обратной совместимости, если где-то еще остались ссылки ?id=)
  if (path === '/dashboard/join') return <JoinMeeting />;

  // НОВОЕ
  if (path.startsWith('/meetings/')) return <JoinMeeting />;

  return <LoginPage />;
}

export default App;