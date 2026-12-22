import 'dart:io';

import 'package:flutter/material.dart';

const apiUrl = String.fromEnvironment(
  'API_URL',
  defaultValue: 'http://127.0.0.1:8090',
);

void main() => runApp(MainApp(ready: isApiReady()));

Future<bool> isApiReady() async {
  final client = HttpClient()..connectionTimeout = const Duration(seconds: 3);
  try {
    final request = await client.getUrl(Uri.parse('$apiUrl/ready'));
    final response = await request.close();
    await response.drain<void>();
    return response.statusCode == HttpStatus.ok;
  } on IOException {
    return false;
  } finally {
    client.close();
  }
}

class MainApp extends StatelessWidget {
  const MainApp({super.key, required this.ready});

  final Future<bool> ready;

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Tecnomóvil POS',
      home: Scaffold(
        appBar: AppBar(title: const Text('Tecnomóvil POS')),
        body: Center(
          child: FutureBuilder(
            future: ready,
            builder: (context, snapshot) => Text(switch (snapshot.data) {
              null => 'Consultando la API…',
              true => 'API y base de datos disponibles.',
              false => 'Sin conexión con la API en $apiUrl.',
            }),
          ),
        ),
      ),
    );
  }
}
