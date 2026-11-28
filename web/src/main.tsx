import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { createBrowserRouter, RouterProvider } from 'react-router-dom'
import './styles.css'
import './i18n'
import { AuthGate } from './auth'
import { Layout } from './components/Layout'
import { OverviewPage } from './pages/Overview'
import { IpLookupPage } from './pages/IpLookup'
import { ExportersPage } from './pages/Exporters'
import { MacHistoryPage } from './pages/MacHistory'
import { AlertsPage } from './pages/Alerts'
import { MailPage } from './pages/Mail'
import { SettingsPage } from './pages/Settings'
import { TimelinePage } from './pages/Timeline'
import { AuditPage } from './pages/Audit'
import { ComingSoonPage } from './pages/ComingSoon'

const router = createBrowserRouter([
  {
    path: '/',
    element: <Layout />,
    children: [
      { index: true, element: <OverviewPage /> },
      { path: 'ip', element: <IpLookupPage /> },
      { path: 'ip/:ip', element: <IpLookupPage /> },
      { path: 'timeline/:ip', element: <TimelinePage /> },
      { path: 'mac/:mac', element: <MacHistoryPage /> },
      { path: 'alerts', element: <AlertsPage /> },
      { path: 'exporters', element: <ExportersPage /> },
      { path: 'users', element: <ComingSoonPage feature="nav.users" /> },
      { path: 'mail', element: <MailPage /> },
      { path: 'audit', element: <AuditPage /> },
      { path: 'backup', element: <ComingSoonPage feature="nav.backup" /> },
      { path: 'settings', element: <SettingsPage /> },
    ],
  },
])

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <AuthGate>
      <RouterProvider router={router} />
    </AuthGate>
  </StrictMode>,
)
