import 'package:flutter_test/flutter_test.dart';
import 'package:tecnomovil_pos/main.dart';

void main() {
  for (final (ready, message) in [
    (true, 'API y base de datos disponibles.'),
    (false, 'Sin conexión con la API'),
  ]) {
    testWidgets('muestra el estado de la API: $ready', (tester) async {
      await tester.pumpWidget(MainApp(ready: Future.value(ready)));
      await tester.pump();
      expect(find.textContaining(message), findsOneWidget);
    });
  }
}
