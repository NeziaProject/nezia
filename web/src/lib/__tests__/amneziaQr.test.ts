import { describe, expect, it } from 'vitest';
import { buildAmneziaQrSeries } from '../amneziaQr';

function decodeB64Url(s: string): Uint8Array {
  const std = s.replace(/-/g, '+').replace(/_/g, '/');
  const pad = '='.repeat((4 - (std.length % 4)) % 4);
  const bin = atob(std + pad);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i += 1) {
    out[i] = bin.charCodeAt(i);
  }
  return out;
}

describe('buildAmneziaQrSeries', () => {
  it('keeps short vpn:// URI as a single QR code', () => {
    const uri = 'vpn://AAAA_short_uri_payload';
    const res = buildAmneziaQrSeries(uri);
    expect(res.isMultipart).toBe(false);
    expect(res.chunks).toEqual([uri]);
  });

  it('splits large AWG 3.1 Mode A vpn:// URI into 2 Amnezia QDataStream chunks', () => {
    const raw = new Uint8Array(2100);
    for (let i = 0; i < raw.length; i += 1) {
      raw[i] = (i * 31) & 0xff;
    }
    let bin = '';
    for (let i = 0; i < raw.length; i += 1) {
      bin += String.fromCharCode(raw[i] ?? 0);
    }
    const uri = 'vpn://' + btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');

    const res = buildAmneziaQrSeries(uri);
    expect(res.isMultipart).toBe(true);
    expect(res.chunks.length).toBe(2);

    const rebuilt = new Uint8Array(raw.length);
    let offset = 0;
    for (let idx = 0; idx < res.chunks.length; idx += 1) {
      const pkt = decodeB64Url(res.chunks[idx] ?? '');
      const view = new DataView(pkt.buffer);
      expect(view.getInt16(0, false)).toBe(1984); // 0x07C0 magic
      expect(view.getUint8(2)).toBe(2);
      expect(view.getUint8(3)).toBe(idx);
      const sliceLen = view.getUint32(4, false);
      expect(pkt.length).toBe(8 + sliceLen);
      rebuilt.set(pkt.subarray(8), offset);
      offset += sliceLen;
    }
    expect(offset).toBe(raw.length);
    expect(rebuilt).toEqual(raw);
  });

  it('returns empty series for empty URI', () => {
    expect(buildAmneziaQrSeries('')).toEqual({ chunks: [], isMultipart: false });
  });
});
