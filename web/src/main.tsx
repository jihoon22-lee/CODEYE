import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './App';
import { ErrorBoundary } from './ErrorBoundary';
import { createApi } from './api';
import { browserStorage, createIdempotency } from './idempotency';
import { createRouter } from './router';
import { createSessionController } from './session';
import '../../internal/report/reportui/tokens.css';
import '../../internal/report/reportui/font.css';
import './style.css';

const api = createApi();
const controller = createSessionController(api);
const idempotency = createIdempotency(browserStorage());
// The route is read before the session controller removes the launch token from the fragment
// (it keeps the linked run as #/projects/ID/runs/ID).
const router = createRouter();

createRoot(document.getElementById('root')!).render(<StrictMode><ErrorBoundary resetKey="app"><App api={api} controller={controller} idempotency={idempotency} router={router} /></ErrorBoundary></StrictMode>);
