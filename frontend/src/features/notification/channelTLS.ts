import type { NotificationProvider } from '../../lib/api';
import {
  httpAddressSupportsTLS,
  dockerTLSValueValid,
  tlsPairIncomplete
} from '../resource/resourceWorkflow';

export function channelTLS(config: Record<string, string> = {}) {
  return {
    ca: '',
    cert: '',
    key: '',
    skipVerify: config.tls_insecure === 'true',
    savedHTTPS: config.tls_https === 'true',
    savedCA: !!config.tls_ca,
    savedPair: !!config.tls_cert,
    savedSkip: config.tls_insecure === 'true',
    clear: false
  };
}
type Draft = ReturnType<typeof channelTLS>;

export function supportsTLS(
  provider: NotificationProvider | undefined,
  config: Record<string, string>,
  tls: Draft
) {
  const endpoint = provider?.tls_endpoint;
  if (!endpoint) return false;
  const value = config[endpoint]?.trim();
  return value
    ? httpAddressSupportsTLS(value)
    : tls.savedHTTPS &&
        provider.fields.some(
          (field) => field.name === endpoint && field.secret
        );
}

export function channelPairIncomplete(tls: Draft, enabled: boolean) {
  return enabled && !tls.clear && tlsPairIncomplete(tls.cert, tls.key);
}

export function tlsError(tls: Draft, enabled: boolean) {
  if (tls.clear) return '';
  if (!enabled)
    return tls.savedCA || tls.savedPair || tls.savedSkip
      ? '非 HTTPS 地址请先清除已保存的 TLS 配置'
      : '';
  if (
    [tls.ca, tls.cert, tls.key].some(
      (value) => value.trim() && !dockerTLSValueValid(value)
    )
  )
    return '请检查证书和私钥格式';
  return '';
}

export function providerConfig(
  config: Record<string, string>,
  tls: Draft,
  enabled: boolean
) {
  const result = { ...config };
  if (enabled && !tls.clear) {
    if (tls.ca.trim()) result.tls_ca = tls.ca.trim();
    if (tls.cert.trim()) result.tls_cert = tls.cert.trim();
    if (tls.key.trim()) result.tls_key = tls.key.trim();
    if (tls.skipVerify || tls.savedSkip)
      result.tls_insecure = String(tls.skipVerify);
  }
  return result;
}
