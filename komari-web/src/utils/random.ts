const DEFAULT_ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";

/** Cryptographically secure random string without modulo bias. */
export function secureRandomString(length: number, alphabet = DEFAULT_ALPHABET): string {
  if (length <= 0 || alphabet.length === 0) return "";
  const charsLen = alphabet.length;
  const maxValid = 256 - (256 % charsLen);
  const buf = new Uint8Array(Math.max(length * 2, 16));
  let result = "";
  while (result.length < length) {
    crypto.getRandomValues(buf);
    for (let i = 0; i < buf.length && result.length < length; i++) {
      if (buf[i] < maxValid) {
        result += alphabet.charAt(buf[i] % charsLen);
      }
    }
  }
  return result;
}

/** Cryptographically secure UUIDv4 generator. */
export function secureRandomUUID(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}
