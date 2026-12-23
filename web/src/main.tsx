import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter, useNavigate } from 'react-router-dom';
import { SunsetProvider, Toaster } from '@coditas-ai/sunset-ui';
import '@coditas-ai/sunset-ui/styles.css';
import '@coditas-ai/sunset-ui/base.css';
import './styles/app.css';
import { App } from './App';
import { captureTokenFromLocation } from './api/auth';

// Move the sign-in token from the `#token=` link into storage and out of the URL
// before anything renders or any request is made.
captureTokenFromLocation();
// Pasting the link into an already open tab only changes the hash: pick it up and start over.
window.addEventListener('hashchange', () => {
  if (captureTokenFromLocation()) window.location.reload();
});

/** SunsetProvider wired to React Router so every Sunset link navigates client-side. */
function Root() {
  const navigate = useNavigate();
  return (
    <SunsetProvider canvas theme="dark" storageKey="devtakeoff-theme" navigate={(href) => navigate(href)}>
      <App />
      <Toaster />
    </SunsetProvider>
  );
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <BrowserRouter>
      <Root />
    </BrowserRouter>
  </StrictMode>,
);
