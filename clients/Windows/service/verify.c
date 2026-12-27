/* The only trust anchor is the public key in the running application's PE.
   The signed bytes are the original Windows SHA256SUMS.txt, including LF. */
#define WIN32_LEAN_AND_MEAN
#include "update.h"
#include <bcrypt.h>
#include <wincrypt.h>
#include <string.h>
#include <stdlib.h>

static int sha256(const void *bytes, DWORD size, BYTE digest[32]) {
    BCRYPT_ALG_HANDLE alg = NULL;
    BCRYPT_HASH_HANDLE hash = NULL;
    DWORD length, got;
    BYTE *object = NULL;
    int ok = BCryptOpenAlgorithmProvider(&alg, BCRYPT_SHA256_ALGORITHM, NULL, 0) >= 0
        && BCryptGetProperty(alg, BCRYPT_OBJECT_LENGTH, (BYTE *)&length, sizeof length, &got, 0) >= 0
        && (object = malloc(length))
        && BCryptCreateHash(alg, &hash, object, length, NULL, 0, 0) >= 0
        && BCryptHashData(hash, (BYTE *)bytes, size, 0) >= 0
        && BCryptFinishHash(hash, digest, 32, 0) >= 0;
    if (hash) BCryptDestroyHash(hash);
    free(object);
    if (alg) BCryptCloseAlgorithmProvider(alg, 0);
    return ok;
}

static int verify_signature(const BYTE *signature, BYTE digest[32]) {
    HRSRC res = FindResourceW(NULL, L"IDR_UPDATE_KEY", RT_RCDATA);
    HGLOBAL data = res ? LoadResource(NULL, res) : NULL;
    const char *pem = data ? LockResource(data) : NULL;
    BYTE der[1024];
    DWORD size = sizeof der, length = 0;
    CERT_PUBLIC_KEY_INFO *info = NULL;
    BCRYPT_KEY_HANDLE key = NULL;
    BCRYPT_PKCS1_PADDING_INFO padding = {BCRYPT_SHA256_ALGORITHM};
    int ok = pem && CryptStringToBinaryA(pem, SizeofResource(NULL, res), CRYPT_STRING_BASE64HEADER,
                                         der, &size, NULL, NULL)
        && CryptDecodeObjectEx(X509_ASN_ENCODING, X509_PUBLIC_KEY_INFO, der, size, CRYPT_DECODE_ALLOC_FLAG,
                               NULL, &info, &length)
        && !strcmp(info->Algorithm.pszObjId, szOID_RSA_RSA)
        && CryptImportPublicKeyInfoEx2(X509_ASN_ENCODING, info, 0, NULL, &key)
        && BCryptVerifySignature(key, &padding, digest, 32, (BYTE *)signature,
                                 UPDATE_SIGNATURE, BCRYPT_PAD_PKCS1) >= 0;
    if (key) BCryptDestroyKey(key);
    if (info) LocalFree(info);
    return ok;
}

int update_verify(const UpdateHeader *hdr, const char *sums, const BYTE *zip) {
    static const char digits[] = "0123456789abcdef";
    BYTE digest[32];
    char hex[65];
    if (!hdr->sums_size || hdr->sums_size > UPDATE_MAX_SUMS
        || hdr->zip_size < 22 || hdr->zip_size > UPDATE_MAX_ZIP
        || !memchr(hdr->version, 0, sizeof hdr->version)
        || !sha256(sums, hdr->sums_size, digest) || !verify_signature(hdr->signature, digest)
        || !sha256(zip, hdr->zip_size, digest)) return 0;
    for (unsigned i = 0; i < 32; i++) {
        hex[2*i] = digits[digest[i] >> 4];
        hex[2*i+1] = digits[digest[i] & 15];
    }
    hex[64] = 0;
    return update_manifest(sums, hdr->sums_size, hdr->version, LOFT_VERSION, UPDATE_ARCH, hex);
}
