import { createRoot } from 'react-dom/client';
import { Studio } from './Studio';
import { Simulator } from '../../simulator/Simulator';
import '../../design-system/dictello/tokens.css';
import '../../design-system/generated/eink.css';

import './style.css';
import "./workspace.css";

const simulator = location.pathname === '/simulator';
document.title = simulator ? 'Pocket Simulator' : 'Pocket Studio';
createRoot(document.getElementById('root')!).render(simulator ? <Simulator /> : <Studio />);
