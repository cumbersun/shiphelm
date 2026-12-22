/** @description Notification announcement module routes. @owner Codrive */
import { Routes, Route } from 'react-router-dom';
import List from './List';
import Editor from './Editor';
import Detail from './Detail';
import Audit from './Audit';
import './announcements.css';
export default function Announcements() {
    return <Routes><Route index element={<List />} /><Route path="new" element={<Editor />} /><Route path="audit" element={<Audit />} /><Route path=":id/edit" element={<Editor />} /><Route path=":id" element={<Detail />} /></Routes>;
}
