<script lang="ts">
	import { API_URL } from '$app/env/public';

	const ready = fetch(`${API_URL}/ready`).then((res) => res.ok);
</script>

<svelte:head>
	<title>Tecnomóvil</title>
</svelte:head>

<h1>Tecnomóvil</h1>
<p role="status">
	{#await ready}
		Consultando la API…
	{:then ok}
		{ok ? 'API y base de datos disponibles.' : 'La API responde, pero la base de datos no.'}
	{:catch}
		Sin conexión con la API en {API_URL}.
	{/await}
</p>
