import { defineEnvVars } from '@sveltejs/kit/env';

export const variables = defineEnvVars({
	API_URL: {
		public: true,
		static: true,
		description: 'Dirección de la API. Se fija al compilar; en desarrollo viene de .env.development.',
		schema: (value) => {
			if (!value) throw new Error('Falta API_URL');
			return value;
		}
	}
});
