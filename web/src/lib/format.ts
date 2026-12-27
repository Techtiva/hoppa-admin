import type { Device } from './types';

export const fmtId = (id: string) => id.replace(/(\d{3})(?=\d)/g, '$1 ');

export const deviceName = (d: Device) => d.alias || d.hostname || fmtId(d.id);
