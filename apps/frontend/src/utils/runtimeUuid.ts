interface RuntimeCrypto {
    randomUUID?: () => string;
    getRandomValues?: (values: Uint8Array) => Uint8Array;
}

function fillFallbackRandomValues(values: Uint8Array) {
    for (let index = 0; index < values.length; index += 1) {
        values[index] = Math.floor(Math.random() * 256);
    }
    return values;
}

/**
 * Generates a UUID in secure contexts, HTTP development environments, and tests.
 * Browsers may expose `crypto` but hide or reject `randomUUID` outside a secure context.
 */
export function createRuntimeUuid(
    cryptoApi: RuntimeCrypto | undefined = globalThis.crypto as RuntimeCrypto | undefined,
) {
    if (typeof cryptoApi?.randomUUID === 'function') {
        try {
            return cryptoApi.randomUUID();
        } catch {
            // Continue with the compatible implementation below.
        }
    }

    const bytes = new Uint8Array(16);
    if (typeof cryptoApi?.getRandomValues === 'function') {
        cryptoApi.getRandomValues(bytes);
    } else {
        // Uniqueness is sufficient for temporary row IDs and request correlation keys.
        fillFallbackRandomValues(bytes);
    }

    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;
    const hex = Array.from(bytes, (value) => value.toString(16).padStart(2, '0')).join('');
    return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}
