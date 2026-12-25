module.exports = {
  // if the app is supposed to run on Github Pages in a subfolder, use the following config:
  // publicPath: process.env.NODE_ENV === "production" ? "/townsquare/" : "/"
  publicPath: process.env.NODE_ENV === "production" ? "/" : "/",
  devServer: {
    host: "0.0.0.0",
    port: Number(process.env.PORT || 18081),
    allowedHosts: "all"
    // 允许局域网手机/平板通过电脑局域网 IP 访问
  }
};
