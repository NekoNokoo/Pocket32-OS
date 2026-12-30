#include <pocket32/language.hpp>
#include <cassert>
#include <string>
#include <fstream>
#include <iterator>
int main(int argc, char** argv) {
  using namespace pocket;
  assert(argc == 2);
  assert(std::string_view(tr("Панели")) == "Панели");
  std::ifstream file(argv[1]);
  std::string pack((std::istreambuf_iterator<char>(file)), {});
  auto broken = pack;
  broken.replace(broken.find("Computer %u"), 11, "Computer %n");
  assert(!language.load(broken.data(), broken.size()));
  assert(language.load(pack.data(), pack.size()));
  assert(std::string_view(tr("Панели")) == "Dashboards");
  assert(std::string_view(tr("Компьютер %u")) == "Computer %u");
  assert(std::string_view(tr("Неизвестно123")) == "Неизвестно123");
  assert(!language.load(pack.data(), 3));
  assert(std::string_view(tr("Панели")) == "Панели");
  char attack[] = "Pocket32/en/1\nКомпьютер %u\t%n\n";
  assert(!language.load(attack, sizeof(attack)-1));
}
