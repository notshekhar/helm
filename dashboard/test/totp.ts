import { createHmac } from "node:crypto";

// RFC 6238 codes, as an authenticator app makes them: SHA-1, 6 digits,
// 30-second steps — what internal/operator checks.

function base32(secret: string): Buffer {
    const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
    let bits = "";
    for (const ch of secret.replace(/=+$/, "").toUpperCase()) {
        const v = alphabet.indexOf(ch);
        if (v < 0) throw new Error(`not base32: ${ch}`);
        bits += v.toString(2).padStart(5, "0");
    }
    const bytes = bits.match(/.{8}/g) ?? [];
    return Buffer.from(bytes.map((b) => parseInt(b, 2)));
}

export function totp(secret: string, step = Math.floor(Date.now() / 30_000)): string {
    const counter = Buffer.alloc(8);
    counter.writeBigUInt64BE(BigInt(step));
    const mac = createHmac("sha1", base32(secret)).update(counter).digest();
    const offset = mac[mac.length - 1] & 0xf;
    const n = (mac.readUInt32BE(offset) & 0x7fffffff) % 1_000_000;
    return n.toString().padStart(6, "0");
}
