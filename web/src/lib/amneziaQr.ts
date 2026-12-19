import QRCode from 'qrcode';

// Native AmneziaVPN multi-part QR encoder (QDataStream Big-Endian -> Base64Url):
//   int16  qrMagicCode = 1984 (0x07C0)
//   uint8  chunksCount
//   uint8  chunkIndex (0-based)
//   uint32 sliceLength
//   bytes  sliceData

const QR_MAGIC_CODE = 1984;
const SINGLE_QR_CHAR_LIMIT = 1800;
const MAX_CHUNK_BYTES = 1450;

function base64UrlToBytes(b64url: string): Uint8Array | null {
  try {
    const std = b64url.replace(/-/g, '+').replace(/_/g, '/');
    const padLen = (4 - (std.length % 4)) % 4;
    const bin = atob(std + '='.repeat(padLen));
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i += 1) {
      bytes[i] = bin.charCodeAt(i);
    }
    return bytes;
  } catch {
    return null;
  }
}

function bytesToBase64Url(bytes: Uint8Array): string {
  let bin = '';
  for (let i = 0; i < bytes.length; i += 1) {
    bin += String.fromCharCode(bytes[i] ?? 0);
  }
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

export interface QrSeries {
  chunks: string[];
  isMultipart: boolean;
}

export function buildAmneziaQrSeries(vpnUri: string): QrSeries {
  if (!vpnUri) return { chunks: [], isMultipart: false };
  if (vpnUri.length <= SINGLE_QR_CHAR_LIMIT) {
    return { chunks: [vpnUri], isMultipart: false };
  }
  if (!vpnUri.startsWith('vpn://')) {
    return { chunks: vpnUri.length <= 2900 ? [vpnUri] : [], isMultipart: false };
  }

  const raw = base64UrlToBytes(vpnUri.slice('vpn://'.length));
  if (!raw || raw.length === 0) {
    return { chunks: [], isMultipart: false };
  }

  const chunksCount = Math.max(2, Math.ceil(raw.length / MAX_CHUNK_BYTES));
  if (chunksCount > 255) {
    return { chunks: [], isMultipart: false };
  }

  const chunkSize = Math.ceil(raw.length / chunksCount);
  const chunks: string[] = [];

  for (let idx = 0; idx < chunksCount; idx += 1) {
    const start = idx * chunkSize;
    const slice = raw.subarray(start, Math.min(raw.length, start + chunkSize));
    const packet = new Uint8Array(8 + slice.length);
    const view = new DataView(packet.buffer);
    view.setInt16(0, QR_MAGIC_CODE, false);
    view.setUint8(2, chunksCount);
    view.setUint8(3, idx);
    view.setUint32(4, slice.length, false);
    packet.set(slice, 8);
    chunks.push(bytesToBase64Url(packet));
  }
  return { chunks, isMultipart: true };
}

export async function renderQrSvgDataUrl(payload: string): Promise<string> {
  return QRCode.toDataURL(payload, {
    errorCorrectionLevel: 'L',
    margin: 2,
    width: 240,
    color: { dark: '#09090B', light: '#FFFFFF' },
  });
}
