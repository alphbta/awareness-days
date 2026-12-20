import LoginPage from './LoginPage';
import RoleSelect from './RoleSelect';
import OrganizerDashboard from './OrganizerDashboard';
import CreateMeeting from './CreateMeeting';
import JoinMeeting from './JoinMeeting';
import MeetingResults from './MeetingResults';

function App() {
  const path = window.location.pathname;

  if (path === '/role') return <RoleSelect />;
  if (path === '/dashboard/create') return <CreateMeeting />;
  if (path === '/dashboard') return <OrganizerDashboard />;

  // Результаты встречи: /meetings/:linkToken/results
  if (path.startsWith('/meetings/') && path.endsWith('/results')) {
    return <MeetingResults />;
  }

  // Старый вариант
  if (path === '/dashboard/join') return <JoinMeeting />;

  if (path.startsWith('/meetings/')) return <JoinMeeting />;

  return <LoginPage />;
}

export default App;