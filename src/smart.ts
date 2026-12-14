import type { ComponentType } from 'react';
import { CalendarIcon, StarIcon, SunIcon } from './components/Icons';

export type SmartListId = 'myday' | 'important' | 'planned';

export type Selection =
  | { kind: 'list'; id: string }
  | { kind: 'smart'; id: SmartListId };

type SmartListDefinition = {
  id: SmartListId;
  name: string;
  color: string;
  Icon: ComponentType<{ className?: string }>;
};

export const SMART_LISTS: SmartListDefinition[] = [
  { id: 'myday', name: '我的一天', color: '#2564cf', Icon: SunIcon },
  { id: 'important', name: '重要', color: '#b7791f', Icon: StarIcon },
  { id: 'planned', name: '计划内', color: '#0f7b8a', Icon: CalendarIcon },
];
