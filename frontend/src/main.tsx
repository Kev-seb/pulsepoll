import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Route, Routes } from 'react-router'
import { AuthProvider } from './auth/AuthContext'
import { Layout } from './components/Layout'
import { RequireAuth } from './components/RequireAuth'
import { LoginPage, SignupPage } from './pages/AuthPages'
import { CreatePoll } from './pages/CreatePoll'
import { Dashboard } from './pages/Dashboard'
import { Landing, NotFound } from './pages/Landing'
import { PollPage } from './pages/PollPage'
import { PresentPage } from './pages/PresentPage'
import './styles.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <BrowserRouter>
      <AuthProvider>
        <Routes>
          <Route path="/p/:id/present" element={<PresentPage />} />
          <Route element={<Layout />}>
            <Route index element={<Landing />} />
            <Route path="login" element={<LoginPage />} />
            <Route path="signup" element={<SignupPage />} />
            <Route path="p/:id" element={<PollPage />} />
            <Route path="dashboard" element={<RequireAuth><Dashboard /></RequireAuth>} />
            <Route path="new" element={<RequireAuth><CreatePoll /></RequireAuth>} />
            <Route path="*" element={<NotFound />} />
          </Route>
        </Routes>
      </AuthProvider>
    </BrowserRouter>
  </StrictMode>,
)
