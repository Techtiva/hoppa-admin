'use client';
import { Autocomplete, Chip, TextField } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Group } from '@/lib/types';

/** Multi-select of client groups. */
export default function GroupPicker({ groups, value, onChange, label, helperText, disabled }: {
  groups: Group[];
  value: number[];
  onChange: (ids: number[]) => void;
  label: string;
  helperText?: string;
  disabled?: boolean;
}) {
  const { t } = useTranslation();
  const selected = groups.filter((g) => value.includes(g.id));
  return (
    <Autocomplete
      multiple
      disabled={disabled}
      options={groups}
      value={selected}
      getOptionLabel={(g) => g.name}
      isOptionEqualToValue={(a, b) => a.id === b.id}
      onChange={(_, v) => onChange(v.map((g) => g.id))}
      noOptionsText={t('groups.noOptions')}
      renderValue={(v, getItemProps) => v.map((g, i) => <Chip size="small" label={g.name} {...getItemProps({ index: i })} key={g.id} />)}
      renderInput={(params) => <TextField {...params} label={label} helperText={helperText} />}
    />
  );
}
