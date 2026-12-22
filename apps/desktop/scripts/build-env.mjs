// Build-environment matrix. Selected via AICP_BUILD_ENV (default: test).
export const ENVS = {
	test: {
		name: 'test',
		webUrl: 'https://gate-codriver-test.gatexsecurity.com',
		apiBase: 'https://gate-codriver-test.gatexsecurity.com',
		apiBaseUnauth: 'https://gate-aicp.test.halftrust.xyz',
		nexusApiBase: 'https://nexus-wiki-test.gateio.tech',
		// gatewayBackendUrl: 'http://gate-aicp.dev.halftrust.xyz',
		productName: 'Codriver-Test',
		appId: 'com.gateai.aicp.desktop.test',
	},
	local: {
		name: 'local',
		webUrl: 'http://127.0.0.1:5173',
		apiBase: 'http://127.0.0.1:3460',
		apiBaseUnauth: 'https://gate-aicp.test.halftrust.xyz',
		nexusApiBase: 'https://nexus-wiki-test.gateio.tech',
		// gatewayBackendUrl: 'http://127.0.0.1:9580',
		productName: 'Codriver-Local',
		appId: 'com.gateai.aicp.desktop.local',
	},
	production: {
		name: 'production',
		webUrl: 'https://gate-codriver.gatexsecurity.com',
		apiBase: 'https://gate-codriver.gatexsecurity.com',
		apiBaseUnauth: 'http://gate-codriver.fulltrust.link',
		nexusApiBase: 'https://nexus-wiki.gateio.tech',
		// gatewayBackendUrl: 'http://gate-codriver.fulltrust.link',
		productName: 'Codriver',
		appId: 'com.gateai.aicp.desktop',
	},
};

export const BUILD_ENV = ENVS[process.env.AICP_BUILD_ENV ?? 'test'] ?? ENVS.test;
