import { lazy } from 'react';

// Only the diagnostic file screen needs the generated schema validator.
export const DoctorView = lazy(() => import('./DoctorView').then(m => ({ default: m.DoctorView })));
