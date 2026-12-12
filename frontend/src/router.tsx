import { PackagesPage } from './pages/PackagesPage';
import { Navigate, Route, Routes } from 'react-router-dom';
import { AppShell } from './components/AppShell';
import { CoursePage } from './pages/CoursePage';
import { HistoryPage } from './pages/HistoryPage';
import { HomePage } from './pages/HomePage';
import { LearningMapPage } from './pages/LearningMapPage';
import { LibraryPage } from './pages/LibraryPage';
import { SettingsPage } from './pages/SettingsPage';
import { RecordsPage } from './pages/RecordsPage';

export function App(){return <Routes><Route element={<AppShell/>}><Route index element={window.go?.main?.App ? <HomePage/> : <PackagesPage/>}/><Route path="explore" element={<HomePage/>}/><Route path="packages" element={window.go?.main?.App ? <Navigate to="/" replace/> : <PackagesPage/>}/><Route path="records" element={<RecordsPage/>}/><Route path="map" element={<LearningMapPage/>}/><Route path="library" element={<LibraryPage/>}/><Route path="history" element={<HistoryPage/>}/><Route path="settings" element={<SettingsPage/>}/><Route path="course/:courseId" element={<CoursePage/>}/></Route><Route path="*" element={<Navigate to="/" replace/>}/></Routes>}
