import { expect, test } from "bun:test";
import { totp } from "./totp";

test("RFC 6238 vector: T=59 gives …287082", () => {
    // "12345678901234567890" in base32; the RFC's 8-digit code is 94287082.
    expect(totp("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", 1)).toBe("287082");
});
