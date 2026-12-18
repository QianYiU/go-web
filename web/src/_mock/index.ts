import { setupWorker } from "msw/browser";
import { mockTokenExpired } from "./handlers/_demo";
import { menuList } from "./handlers/_menu";
import { onlineUsers } from "./handlers/_online-user";
import { auth, permissions, roles, userList, users } from "./handlers/_user";

const handlers = [...auth, userList, ...users, ...roles, ...permissions, mockTokenExpired, menuList, ...onlineUsers];
const worker = setupWorker(...handlers);

export { worker };
