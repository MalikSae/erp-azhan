import React, { useEffect, useId, useState } from 'react';
import FormField from './FormField';

const HEX = /^#[0-9a-f]{6}$/i;

// Field warna: kotak warna (pemilih bawaan browser) dan kode hex. `value` selalu #RRGGBB.
// Kode yang tidak sah dikembalikan ke nilai terakhir saat field ditinggalkan.
const ColorInput = ({ label, value, onChange, name, className = '' }) => {
  const generatedId = useId();
  const inputId = name || generatedId;
  const [teks, setTeks] = useState(value || '');

  useEffect(() => { setTeks(value || ''); }, [value]);

  const terapkan = () => {
    const mentah = teks.trim();
    const hex = mentah.startsWith('#') ? mentah : `#${mentah}`;
    if (HEX.test(hex)) onChange(hex.toUpperCase());
    else setTeks(value || '');
  };

  return (
    <FormField label={label} htmlFor={inputId} className={className}>
      <div className="flex items-center gap-2">
        <div className="relative h-9 w-9 shrink-0 overflow-hidden rounded-lg border border-neutral-300 focus-within:ring-2 focus-within:ring-primary-500">
          <div aria-hidden="true" className="absolute inset-0" style={{ backgroundColor: HEX.test(value || '') ? value : undefined }} />
          <input
            type="color"
            aria-label={label ? `Pilih ${label.toLowerCase()}` : 'Pilih warna'}
            value={HEX.test(value || '') ? value.toLowerCase() : '#ffffff'}
            onChange={(e) => onChange(e.target.value.toUpperCase())}
            className="absolute inset-0 h-full w-full cursor-pointer opacity-0"
          />
        </div>
        <input
          id={inputId}
          name={name}
          type="text"
          maxLength={7}
          value={teks.toUpperCase()}
          onChange={(e) => setTeks(e.target.value)}
          onBlur={terapkan}
          onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); terapkan(); } }}
          className="h-9 w-full min-w-0 rounded-lg border border-neutral-300 bg-white px-3 font-mono text-sm text-neutral-900 focus:outline-none"
        />
      </div>
    </FormField>
  );
};

export default ColorInput;
