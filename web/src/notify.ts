import { notifications } from "@mantine/notifications";
import { errorText } from "./api";

/** The one way to show a failed action: red, the server's message, 10 s (long ones may ask for more). */
export function showError(error: unknown, autoClose: number | false = 10000) {
  notifications.show({ color: "red", message: errorText(error), autoClose });
}
