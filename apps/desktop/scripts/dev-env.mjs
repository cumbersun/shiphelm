import { ENVS } from './build-env.mjs';

function argValue(argv, name) {
	for (let i = 0; i < argv.length; i++) {
		const arg = argv[i];
		if (arg === `--${name}`) return argv[i + 1] ?? '';
		if (arg === `${name}`) return argv[i + 1] ?? '';
		if (arg.startsWith(`--${name}=`)) return arg.slice(name.length + 3);
		if (arg.startsWith(`${name}=`)) return arg.slice(name.length + 1);
	}
	return '';
}

function normalizeEnv(value) {
	if (value === 'test' || value === 'production' || value === 'local') return value;
	return 'local';
}

export function resolveDevEnvironment({ argv = process.argv.slice(2), baseEnv = process.env } = {}) {
	const selected = normalizeEnv(argValue(argv, 'env') || baseEnv.AICP_BUILD_ENV);
	const cfg = ENVS[selected] ?? ENVS.local;
	const env = { ...baseEnv };

	env.AICP_BUILD_ENV = selected;
	if (selected === 'local') {
		env.AICP_DEV_URL = env.AICP_DEV_URL ?? cfg.webUrl;
		env.AICP_API_BASE = env.AICP_API_BASE ?? env.AICP_BACKEND_URL ?? cfg.apiBase;
		env.CODRIVER_BACKEND_URL = env.CODRIVER_BACKEND_URL ?? env.AICP_INNER_URL ?? 'http://127.0.0.1:9580';
	} else {
		env.AICP_DEV_URL = env.AICP_DEV_URL ?? cfg.webUrl;
		env.AICP_API_BASE = env.AICP_API_BASE ?? cfg.apiBase;
		env.CODRIVER_BACKEND_URL = env.CODRIVER_BACKEND_URL ?? env.AICP_INNER_URL ?? cfg.apiBase;
	}

	return env;
}
